package app.keptbox.keptbox

import android.app.KeyguardManager
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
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

    /** Only asks: for the lock on the whole app, which guards nothing that is encrypted by it. Null: it could not ask now. */
    fun confirm(text: Texts, strong: Boolean = false, done: (Boolean?) -> Unit) {
        if (!activity.getSystemService(KeyguardManager::class.java).isDeviceSecure) return done(true) // the phone has no lock of its own
        if (!canAsk()) return done(null)
        // A fingerprint reader that needs an update, say, is no reason to let anyone in: the PIN alone, then.
        val asks = BiometricManager.from(activity)
        val either = (if (strong) BIOMETRIC_STRONG else BIOMETRIC_WEAK) or DEVICE_CREDENTIAL
        val kinds = listOf(either, DEVICE_CREDENTIAL).firstOrNull { asks.canAuthenticate(it) == BiometricManager.BIOMETRIC_SUCCESS } ?: either
        val prompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) = done(true)
            override fun onAuthenticationError(code: Int, message: CharSequence) = done(false)
        })
        prompt.authenticate(BiometricPrompt.PromptInfo.Builder().setTitle(text.title).setSubtitle(text.subtitle).setAllowedAuthenticators(kinds).build())
    }

    class Texts(val title: String, val subtitle: String, val cancel: String)

    private fun ask(cipher: Cipher, text: Texts, failed: (String) -> Unit, cancelled: () -> Unit, passed: (Cipher) -> Unit) {
        if (!canAsk()) return cancelled()
        val prompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                try {
                    passed(result.cryptoObject!!.cipher!!)
                } catch (e: Exception) {
                    Diagnostics.note(activity, "vault lock", e)
                    failed("failed")
                }
            }

            override fun onAuthenticationError(code: Int, message: CharSequence) {
                val gaveUp = code == BiometricPrompt.ERROR_USER_CANCELED || code == BiometricPrompt.ERROR_NEGATIVE_BUTTON || code == BiometricPrompt.ERROR_CANCELED
                if (gaveUp) cancelled() else failed(message.toString())
            }
        })
        val info = BiometricPrompt.PromptInfo.Builder().setTitle(text.title).setSubtitle(text.subtitle).setAllowedAuthenticators(allowed)
        if (allowed and DEVICE_CREDENTIAL == 0) info.setNegativeButtonText(text.cancel)
        prompt.authenticate(info.build(), BiometricPrompt.CryptoObject(cipher))
    }
}
