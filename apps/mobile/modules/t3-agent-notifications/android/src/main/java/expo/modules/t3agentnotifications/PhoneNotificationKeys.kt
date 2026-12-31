package expo.modules.t3agentnotifications

import android.content.Context
import android.util.AtomicFile
import android.util.Base64
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.security.SecureRandom

/**
 * The key each server seals its alert text with. The files are under noBackupFilesDir because
 * SharedPreferences are backed up with the app.
 */
object PhoneNotificationKeys {
  private const val DIRECTORY = "t3-notification-keys"
  private const val KEY_BYTES = 32

  /** The environment's key, made on first use or in place of a damaged file. */
  @Synchronized
  fun keyFor(context: Context, environmentId: String): String {
    val key = read(context, environmentId) ?: ByteArray(KEY_BYTES).also {
      SecureRandom().nextBytes(it)
      write(context, environmentId, it)
    }
    return Base64.encodeToString(key, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)
  }

  @Synchronized
  fun read(context: Context, environmentId: String): ByteArray? = try {
    file(context, environmentId).readFully().takeIf { it.size == KEY_BYTES }
  } catch (_: IOException) {
    null
  }

  /** Deletes the key of every environment not listed. */
  @Synchronized
  fun keepOnly(context: Context, environmentIds: List<String>) {
    val kept = environmentIds.map(::fileName).toSet()
    directory(context).listFiles()?.forEach {
      // AtomicFile may leave a .new or .bak beside a key.
      if (it.name.substringBefore('.') !in kept) it.delete()
    }
  }

  internal fun write(context: Context, environmentId: String, key: ByteArray) {
    directory(context).mkdirs()
    val file = file(context, environmentId)
    val stream = file.startWrite()
    try {
      stream.write(key)
      file.finishWrite(stream)
    } catch (error: IOException) {
      file.failWrite(stream)
      throw error
    }
    // finishWrite only logs a failed rename, and an unsaved key would open nothing.
    if (!file.readFully().contentEquals(key)) throw IOException("The key was not saved")
  }

  private fun directory(context: Context) = File(context.noBackupFilesDir, DIRECTORY)

  private fun file(context: Context, environmentId: String) =
    AtomicFile(File(directory(context), fileName(environmentId)))

  private fun fileName(environmentId: String) = MessageDigest.getInstance("SHA-256")
    .digest(environmentId.toByteArray())
    .joinToString("") { "%02x".format(it) }
}
