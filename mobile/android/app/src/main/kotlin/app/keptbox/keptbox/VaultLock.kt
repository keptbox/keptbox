package app.keptbox.keptbox

import android.app.KeyguardManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.biometric.QuestionReset
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Keeps the vault key behind the fingerprint. It is encrypted with a key that lives in the phone's
 * keystore and works once per fingerprint: the cipher is handed to the system prompt, and only
 * comes back usable after the person has passed it. So the check is not a question this app
 * asks itself. Without a fingerprint the app cannot read what it stored, and neither can anything
 * else that gets hold of its files. Only a strong biometric opens it, never the screen lock's PIN
 * (review F4, 2026-11-12): whoever saw the PIN must not open the vault with it. Adding a fingerprint
 * to the phone ends a key made this way for good: the vault password then opens the vault. Keys made
 * before that change accepted the PIN at creation; the prompt no longer offers it, and turning the
 * fingerprint off and on again makes a key of the new kind.
 */
class VaultLock(private val activity: FragmentActivity) {
    private val alias = "keptbox-vault-lock"
    private val transformation = "AES/GCM/NoPadding"

    private fun store() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    // A strong biometric only, on every version: the PIN is the screen lock's, not the vault's.
    private val allowed = BIOMETRIC_STRONG

    fun available() = BiometricManager.from(activity).canAuthenticate(allowed) == BiometricManager.BIOMETRIC_SUCCESS

    private fun newKey(): SecretKey {
        val spec = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .setUserAuthenticationRequired(true)
            .setInvalidatedByBiometricEnrollment(true)
        if (Build.VERSION.SDK_INT >= 30) {
            spec.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG)
        }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(spec.build())
            generateKey()
        }
    }

    fun forget() {
        store().deleteEntry(alias)
    }

    /** Encrypts [plain] after the person passes. Answers iv and sealed, or null if they did not. */
    fun seal(plain: ByteArray, text: Texts, done: (Map<String, ByteArray>?) -> Unit, failed: (String) -> Unit) {
        forget()
        val cipher = Cipher.getInstance(transformation).apply { init(Cipher.ENCRYPT_MODE, newKey()) }
        ask(cipher, text, failed, { done(null) }) { c -> done(mapOf("iv" to c.iv, "sealed" to c.doFinal(plain))) }
    }

    /** The bytes back, or null if the person went back. "gone" if the key no longer works. */
    fun open(iv: ByteArray, sealed: ByteArray, text: Texts, done: (ByteArray?) -> Unit, failed: (String) -> Unit) {
        val key = store().getKey(alias, null) as SecretKey? ?: return failed("gone")
        val cipher = try {
            Cipher.getInstance(transformation).apply { init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, iv)) }
        } catch (e: KeyPermanentlyInvalidatedException) {
            forget()
            return failed("gone")
        }
        ask(cipher, text, failed, { done(null) }) { c -> done(c.doFinal(sealed)) }
    }

    // Android drops a question asked while the app is on its way out, and never answers it.
    private fun canAsk() = !activity.isFinishing && !activity.supportFragmentManager.isStateSaved

    /** Only asks: for the lock on the whole app, which guards nothing that is encrypted by it. Null: it could not ask now. [overtaken]: another
     * question was asked in its place. */
    fun confirm(text: Texts, strong: Boolean = false, overtaken: () -> Unit, done: (Boolean?) -> Unit) {
        if (!activity.getSystemService(KeyguardManager::class.java).isDeviceSecure) return done(true) // the phone has no lock of its own
        if (!canAsk()) return done(null)
        // A fingerprint reader that needs an update, say, is no reason to let anyone in: the PIN alone, then.
        val asks = BiometricManager.from(activity)
        val either = (if (strong) BIOMETRIC_STRONG else BIOMETRIC_WEAK) or DEVICE_CREDENTIAL
        val kinds = listOf(either, DEVICE_CREDENTIAL).firstOrNull { asks.canAuthenticate(it) == BiometricManager.BIOMETRIC_SUCCESS } ?: either
        val info = BiometricPrompt.PromptInfo.Builder().setTitle(text.title).setSubtitle(text.subtitle).setAllowedAuthenticators(kinds).build()
        ask(info, null, { if (it == OVERTAKEN) overtaken() else done(false) }) { done(true) }
    }

    class Texts(val title: String, val subtitle: String, val cancel: String)

    private fun ask(cipher: Cipher, text: Texts, failed: (String) -> Unit, cancelled: () -> Unit, passed: (Cipher) -> Unit) {
        if (!canAsk()) return cancelled()
        val info = BiometricPrompt.PromptInfo.Builder().setTitle(text.title).setSubtitle(text.subtitle).setAllowedAuthenticators(allowed)
        if (allowed and DEVICE_CREDENTIAL == 0) info.setNegativeButtonText(text.cancel)
        ask(info.build(), BiometricPrompt.CryptoObject(cipher), { why -> if (why == null) cancelled() else failed(why) }) { result ->
            try {
                passed(result.cryptoObject!!.cipher!!)
            } catch (e: Exception) {
                Diagnostics.note(activity, "vault lock", e)
                failed("failed")
            }
        }
    }

    // One question at a time, each answered once. A new one ends the one before: whoever presses the button again sees no
    // question, whatever the phone or the library think ([QuestionReset]).
    private inner class Question(val not: (String?) -> Unit, val passed: (BiometricPrompt.AuthenticationResult) -> Unit) : BiometricPrompt.AuthenticationCallback() {
        var prompt: BiometricPrompt? = null

        fun over(): Boolean {
            if (asked !== this) return false
            asked = null
            return true
        }

        override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
            if (over()) passed(result)
        }

        override fun onAuthenticationError(code: Int, message: CharSequence) {
            if (over()) not(whyNot(code))
        }
    }

    private var asked: Question? = null

    /** [not] hears why not: null when the person went back. */
    private fun ask(info: BiometricPrompt.PromptInfo, crypto: BiometricPrompt.CryptoObject?, not: (String?) -> Unit, passed: (BiometricPrompt.AuthenticationResult) -> Unit) {
        val question = Question(not, passed)
        val before = asked
        asked = question
        if (before == null) return show(question, info, crypto)
        before.prompt?.cancelAuthentication()
        before.not(OVERTAKEN)
        // The phone's late word on the one before must not end the new one.
        Handler(Looper.getMainLooper()).postDelayed({
            if (canAsk()) show(question, info, crypto) else if (question.over()) not(null)
        }, 300)
    }

    private fun show(question: Question, info: BiometricPrompt.PromptInfo, crypto: BiometricPrompt.CryptoObject?) {
        if (asked !== question) return
        QuestionReset.forget(activity)
        val prompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), question)
        question.prompt = prompt
        if (crypto == null) prompt.authenticate(info) else prompt.authenticate(info, crypto)
    }

    companion object {
        const val OVERTAKEN = "overtaken" // another question was asked in its place

        /** Why the phone did not read the finger, as the app says it; null when the person closed the question themselves. */
        fun whyNot(code: Int): String? = when (code) {
            BiometricPrompt.ERROR_USER_CANCELED, BiometricPrompt.ERROR_NEGATIVE_BUTTON -> null
            BiometricPrompt.ERROR_LOCKOUT -> "wait"
            BiometricPrompt.ERROR_LOCKOUT_PERMANENT -> "locked out"
            else -> "unread"
        }
    }
}
