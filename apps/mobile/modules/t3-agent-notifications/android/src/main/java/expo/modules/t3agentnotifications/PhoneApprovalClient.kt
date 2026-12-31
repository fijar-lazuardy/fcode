package expo.modules.t3agentnotifications

import java.net.HttpURLConnection
import java.net.URL
import kotlin.concurrent.thread
import org.json.JSONObject

/**
 * Sends a button's one-use token to the server. There is no later retry: it could approve long
 * after the press.
 */
internal object PhoneApprovalClient {
  private const val PATH = "/api/phone-notifications/answer"
  private const val REPLY_TYPE = "t3.phone-notification-answer"
  const val TOTAL_MS = 8_000L
  private const val CONNECT_MS = 3_000L
  private const val EARLIER_READ_MS = 4_000L
  private const val MAX_REPLY_BYTES = 1024
  private val RESULTS =
    setOf("allowed", "declined", "already_answered", "expired", "changed", "not_allowed", "failed")

  private class Attempt {
    @Volatile var connection: HttpURLConnection? = null
    /** Set once the token may have reached the server without a reply to show for it. */
    @Volatile var uncertain = false
    @Volatile var result: String? = null
  }

  /** The server's result, or "unreachable" or "unconfirmed" when no address gave one. */
  fun answer(addresses: List<String>, token: String, totalMs: Long = TOTAL_MS): String {
    if (totalMs <= 0) return "unreachable"
    val deadline = System.nanoTime() + totalMs * 1_000_000
    val attempt = Attempt()
    val body = JSONObject().put("token", token).toString().toByteArray()
    // On a thread of its own because socket timeouts bound neither name lookup nor the total.
    val worker = thread(isDaemon = true) {
      for ((index, address) in addresses.withIndex()) {
        if (remaining(deadline) <= 0) break
        attempt.result = post(address, body, deadline, index == addresses.lastIndex, attempt)
        if (attempt.result != null) break
      }
    }
    worker.join(totalMs)
    if (worker.isAlive) attempt.connection?.disconnect()
    return attempt.result ?: if (attempt.uncertain) "unconfirmed" else "unreachable"
  }

  private fun remaining(deadline: Long) = (deadline - System.nanoTime()) / 1_000_000

  private fun post(
    address: String,
    body: ByteArray,
    deadline: Long,
    last: Boolean,
    attempt: Attempt
  ): String? {
    var wrote = false
    return try {
      val connection = URL(address.trimEnd('/') + PATH).openConnection() as HttpURLConnection
      attempt.connection = connection
      connection.instanceFollowRedirects = false
      connection.useCaches = false
      connection.requestMethod = "POST"
      connection.doOutput = true
      connection.setRequestProperty("Content-Type", "application/json")
      connection.setRequestProperty("Connection", "close")
      connection.setFixedLengthStreamingMode(body.size)
      connection.connectTimeout = remaining(deadline).coerceIn(1, CONNECT_MS).toInt()
      // Before connecting: the open socket keeps the timeout it was given.
      connection.readTimeout = remaining(deadline)
        .coerceIn(1, if (last) Long.MAX_VALUE else EARLIER_READ_MS).toInt()
      connection.connect()
      if (remaining(deadline) <= 0) return null
      wrote = true
      // Also true while waiting, for a deadline that ends this request from outside.
      val before = attempt.uncertain
      attempt.uncertain = true
      connection.outputStream.use { it.write(body) }
      val status = connection.responseCode
      val result = if (status == 200 || status == 400) trusted(connection, status) else null
      // A server error may follow a request that was carried out; other replies are not ours.
      attempt.uncertain = before || (result == null && status >= 500)
      result
    } catch (_: Exception) {
      if (wrote) attempt.uncertain = true
      null
    } finally {
      attempt.connection?.disconnect()
    }
  }

  private fun trusted(connection: HttpURLConnection, status: Int): String? {
    val stream = if (status == 200) connection.inputStream else connection.errorStream
    val bytes = ByteArray(MAX_REPLY_BYTES + 1)
    var size = 0
    stream?.use {
      while (size < bytes.size) {
        val read = it.read(bytes, size, bytes.size - size)
        if (read < 0) break
        size += read
      }
    }
    if (size > MAX_REPLY_BYTES) return null
    return runCatching {
      val reply = JSONObject(String(bytes, 0, size))
      reply.optString("result").takeIf { reply.optString("type") == REPLY_TYPE && it in RESULTS }
    }.getOrNull()
  }
}
