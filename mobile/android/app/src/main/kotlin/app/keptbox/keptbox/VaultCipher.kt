package app.keptbox.keptbox

import java.io.DataInputStream
import java.io.FileInputStream
import java.io.FileOutputStream
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * The chunks of a vault file, by the phone's own AES, which has hardware behind it. The same format
 * as lib/vault.dart, which checks this code against itself before it is used (cipherAgrees).
 */
object VaultCipher {
    private const val CHUNK = 1 shl 20
    private const val TAG = 16
    private val MAGIC = "KBV1".toByteArray()

    private fun chunks(size: Long) = maxOf(1L, (size + CHUNK - 1) / CHUNK)

    private fun nonce(index: Long, last: Boolean): ByteArray {
        val n = ByteArray(12)
        for (i in 0 until 8) n[4 + i] = (index ushr (56 - 8 * i)).toByte()
        n[0] = if (last) 1 else 0
        return n
    }

    private fun place(id: ByteArray, index: Long, last: Boolean): ByteArray {
        val p = ByteArray(9)
        for (i in 0 until 8) p[i] = (index ushr (56 - 8 * i)).toByte()
        p[8] = if (last) 1 else 0
        return MAGIC + id + p
    }

    private fun cipher(mode: Int, key: ByteArray, id: ByteArray, index: Long, last: Boolean): Cipher =
        Cipher.getInstance("AES/GCM/NoPadding").apply {
            init(mode, SecretKeySpec(key, "AES"), GCMParameterSpec(TAG * 8, nonce(index, last)))
            updateAAD(place(id, index, last))
        }

    /**
     * Adds the chunks of [from] to the end of [to], where the header already is: its [size] bytes, then
     * zeros up to [padded] (lib/vault.dart's paddedSize), so the server sees a rounded size.
     */
    fun seal(from: String, to: String, key: ByteArray, id: ByteArray, size: Long, padded: Long = size) {
        val count = chunks(padded)
        DataInputStream(FileInputStream(from).buffered(CHUNK)).use { input ->
            FileOutputStream(to, true).use { output ->
                val plain = ByteArray(CHUNK)
                for (i in 0 until count) {
                    val last = i == count - 1
                    val n = if (last) (padded - i * CHUNK).toInt() else CHUNK
                    val own = (size - i * CHUNK).coerceIn(0L, n.toLong()).toInt()
                    input.readFully(plain, 0, own)
                    plain.fill(0, own, n)
                    output.write(cipher(Cipher.ENCRYPT_MODE, key, id, i, last).doFinal(plain, 0, n))
                }
            }
        }
    }

    /** Opens the chunks after [skip] bytes of [from] into [to]. Throws if anything was changed. */
    fun open(from: String, to: String, key: ByteArray, id: ByteArray, size: Long, skip: Long) {
        val count = chunks(size)
        DataInputStream(FileInputStream(from).buffered(CHUNK)).use { input ->
            input.skipBytes(skip.toInt())
            FileOutputStream(to).use { output ->
                val sealed = ByteArray(CHUNK + TAG)
                for (i in 0 until count) {
                    val last = i == count - 1
                    val n = (if (last) (size - i * CHUNK).toInt() else CHUNK) + TAG
                    input.readFully(sealed, 0, n)
                    output.write(cipher(Cipher.DECRYPT_MODE, key, id, i, last).doFinal(sealed, 0, n))
                }
            }
        }
    }
}
