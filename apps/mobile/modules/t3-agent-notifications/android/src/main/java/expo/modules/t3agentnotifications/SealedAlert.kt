package expo.modules.t3agentnotifications

import android.util.Base64
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import org.json.JSONObject

/** What `sealed` holds; see `PhoneNotificationSealed` in packages/contracts. */
internal class SealedContent(
  val title: String,
  val project: String,
  val detail: String,
  val detailCut: Boolean,
  val answer: Answer?
) {
  class Answer(val allow: String, val decline: String, val expiresAt: Long)
}

internal object SealedAlert {
  private const val IV_BYTES = 12
  private const val TAG_BITS = 128

  /** Null when the message cannot be opened or read, whatever the reason. */
  fun open(key: ByteArray, data: Map<String, String>): SealedContent? = runCatching {
    val sealed = Base64.decode(data.getValue("sealed"), Base64.DEFAULT)
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(
      Cipher.DECRYPT_MODE,
      SecretKeySpec(key, "AES"),
      GCMParameterSpec(TAG_BITS, sealed, 0, IV_BYTES)
    )
    cipher.updateAAD(additionalData(data).toByteArray())
    parse(JSONObject(String(cipher.doFinal(sealed, IV_BYTES, sealed.size - IV_BYTES))))
  }.getOrNull()

  fun additionalData(data: Map<String, String>): String =
    listOf("kind", "environmentId", "threadId", "alertId", "sentAt")
      .joinToString(",", "[", "]") { name -> data[name]?.let(::quote) ?: "null" }

  // The server authenticates what JSON.stringify wrote. org.json differs: it escapes "/".
  private fun quote(value: String): String {
    val out = StringBuilder("\"")
    value.forEachIndexed { index, char ->
      when {
        char == '"' -> out.append("\\\"")
        char == '\\' -> out.append("\\\\")
        char == '\b' -> out.append("\\b")
        char == '\t' -> out.append("\\t")
        char == '\n' -> out.append("\\n")
        char == '\u000c' -> out.append("\\f")
        char == '\r' -> out.append("\\r")
        char < ' ' || isLoneSurrogate(value, index) ->
          out.append("\\u").append("%04x".format(char.code))
        else -> out.append(char)
      }
    }
    return out.append('"').toString()
  }

  private fun isLoneSurrogate(value: String, index: Int): Boolean {
    val char = value[index]
    return when {
      char.isHighSurrogate() -> value.getOrNull(index + 1)?.isLowSurrogate() != true
      char.isLowSurrogate() -> value.getOrNull(index - 1)?.isHighSurrogate() != true
      else -> false
    }
  }

  private fun parse(json: JSONObject): SealedContent? {
    if (json.opt("v") != 1) return null
    val answer = json.optJSONObject("answer")?.let {
      val allow = it.getString("allow")
      val decline = it.getString("decline")
      SealedContent.Answer(allow, decline, it.getLong("expiresAt"))
    }
    return SealedContent(
      title = json.getString("title"),
      project = json.optString("project"),
      detail = json.optString("detail"),
      detailCut = json.optBoolean("detailCut"),
      answer = answer
    )
  }
}
