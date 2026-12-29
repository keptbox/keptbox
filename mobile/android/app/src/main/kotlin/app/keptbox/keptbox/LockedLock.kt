package app.keptbox.keptbox

import android.app.KeyguardManager
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import androidx.fragment.app.FragmentActivity
import java.security.KeyStore
import java.security.UnrecoverableKeyException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Keeps the key that opens the locked folder on the server (ADR 0064) behind the phone's own lock: the fingerprint,
 * the face or the PIN. It is encrypted with a key in the phone's keystore, which works only for a few seconds after
 * the person has passed the phone's question, so what this app stored is of no use without them.
 *
 * Unlike the vault, the phone's PIN opens it: this is a lock against who picks the phone up, not encryption. A phone
 * with no lock at all opens nothing: there would be nobody to ask.
 */
class LockedLock(private val activity: FragmentActivity, private val lock: VaultLock) {
    private val alias = "keptbox-locked-folder"
    private val transformation = "AES/GCM/NoPadding"
    private val seconds = 15 // long enough for a slow phone to come back from its question

    private fun store() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    fun hasScreenLock(): Boolean = activity.getSystemService(KeyguardManager::class.java).isDeviceSecure

    private fun newKey(): SecretKey {
        val spec = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .setUserAuthenticationRequired(true)
        if (Build.VERSION.SDK_INT >= 30) {
            spec.setUserAuthenticationParameters(seconds, KeyProperties.AUTH_BIOMETRIC_STRONG or KeyProperties.AUTH_DEVICE_CREDENTIAL)
        } else {
            @Suppress("DEPRECATION")
            spec.setUserAuthenticationValidityDurationSeconds(seconds)
        }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(spec.build())
            generateKey()
        }
    }

    // A face the phone itself does not trust with its keys would pass the question and then open nothing: from
    // Android 11 on it is not offered. Before that Android has no such choice together with the PIN.
    private fun ask(text: VaultLock.Texts, failed: (String) -> Unit, done: (Boolean?) -> Unit) =
        lock.confirm(text, strong = Build.VERSION.SDK_INT >= 30, overtaken = { failed(VaultLock.OVERTAKEN) }, done = done)

    fun forget() = store().deleteEntry(alias)

    /** Encrypts [plain] once the person has passed. Null: they went back. */
    fun seal(plain: ByteArray, text: VaultLock.Texts, done: (Map<String, ByteArray>?) -> Unit, failed: (String) -> Unit) {
        if (!hasScreenLock()) return failed("no screen lock")
        ask(text, failed) { passed ->
            if (passed != true) return@ask done(null)
            try {
                forget()
                val cipher = Cipher.getInstance(transformation).apply { init(Cipher.ENCRYPT_MODE, newKey()) }
                done(mapOf("iv" to cipher.iv, "sealed" to cipher.doFinal(plain)))
            } catch (e: Exception) {
                Diagnostics.note(activity, "locked folder", e)
                failed("failed")
            }
        }
    }

    private fun decrypt(iv: ByteArray, sealed: ByteArray): ByteArray? {
        val key = store().getKey(alias, null) as SecretKey? ?: return null
        return Cipher.getInstance(transformation).apply { init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, iv)) }.doFinal(sealed)
    }

    /**
     * The bytes back, or null if the person went back; "gone" when the key works no more, as after the phone's lock was
     * taken away. With [passed] they have just answered the same question for the whole app: they are not asked twice
     * while the phone still takes that answer.
     */
    fun open(iv: ByteArray, sealed: ByteArray, passed: Boolean, text: VaultLock.Texts, done: (ByteArray?) -> Unit, failed: (String) -> Unit) {
        if (!hasScreenLock()) return failed("no screen lock")
        if (passed) runCatching { decrypt(iv, sealed) }.getOrNull()?.let { return done(it) }
        ask(text, failed) { ok ->
            if (ok != true) return@ask done(null)
            try {
                decrypt(iv, sealed)?.let(done) ?: failed("gone")
            } catch (e: KeyPermanentlyInvalidatedException) {
                forget()
                failed("gone")
            } catch (e: UnrecoverableKeyException) {
                forget()
                failed("gone")
            } catch (e: Exception) {
                Diagnostics.note(activity, "locked folder", e)
                failed("failed")
            }
        }
    }
}
