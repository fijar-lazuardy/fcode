package expo.modules.t3agentnotifications

import android.app.AlarmManager
import android.app.KeyguardManager
import android.app.Notification
import android.os.Build
import android.util.Base64
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.util.concurrent.CopyOnWriteArrayList
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import kotlin.concurrent.thread
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

private const val HOUR = 60 * 60 * 1000L
private const val REPLY = "t3.phone-notification-answer"

/** Answers each request with the next reply; a null reply closes the connection unanswered. */
private class FakeServer(private val replies: List<Pair<Int, String>?>) {
  private val socket = ServerSocket(0, 10, InetAddress.getByName("127.0.0.1"))
  val requests = CopyOnWriteArrayList<Pair<String, String>>()
  val url = "http://127.0.0.1:${socket.localPort}"

  init {
    thread(isDaemon = true) {
      while (true) {
        val client = runCatching { socket.accept() }.getOrNull() ?: break
        client.use {
          val input = it.getInputStream()
          fun line(): String {
            val out = StringBuilder()
            while (true) {
              val byte = input.read()
              if (byte < 0 || byte == '\n'.code) return out.toString().trimEnd('\r')
              out.append(byte.toChar())
            }
          }
          val request = line()
          var length = 0
          while (true) {
            val header = line()
            if (header.isEmpty()) break
            if (header.startsWith("content-length:", ignoreCase = true)) {
              length = header.substringAfter(':').trim().toInt()
            }
          }
          val body = ByteArray(length)
          var read = 0
          while (read < length) {
            val count = input.read(body, read, length - read)
            if (count < 0) break
            read += count
          }
          requests += request to String(body)
          val reply = replies.getOrElse(requests.size - 1) { replies.lastOrNull() }
          if (reply != null) {
            val bytes = reply.second.toByteArray()
            it.getOutputStream().write(
              ("HTTP/1.1 ${reply.first} X\r\nContent-Type: application/json\r\n" +
                "Location: http://127.0.0.1:1/\r\n" +
                "Content-Length: ${bytes.size}\r\nConnection: close\r\n\r\n").toByteArray()
            )
            it.getOutputStream().write(bytes)
          }
        }
      }
    }
  }

  fun close() = socket.close()
}

private fun result(value: String, status: Int = 200) =
  status to JSONObject().put("type", REPLY).put("result", value).toString()

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [24, 26, 33, 36], manifest = Config.NONE)
class PhoneAlertsTest : AgentNotificationsFixture() {
  private val key = ByteArray(32) { it.toByte() }
  private val servers = mutableListOf<FakeServer>()

  private val answerTexts = listOf(
    "allow", "decline", "sending", "allowed", "declined", "already_answered", "expired",
    "changed", "not_allowed", "failed", "unreachable", "unconfirmed", "locked"
  ).associateWith { "say $it" }

  @Before
  fun prepare() {
    PhoneAlerts.forgetPresses()
    PhoneNotificationKeys.keepOnly(context, emptyList())
    PhoneNotificationKeys.write(context, "environment", key)
    keyguard().setIsDeviceSecure(false)
    keyguard().setIsDeviceLocked(false)
    phone()
  }

  @After
  fun closeServers() = servers.forEach { it.close() }

  private fun phone(
    addresses: List<String>? = listOf("http://127.0.0.1:1"),
    label: String = "",
    texts: Map<String, String>? = answerTexts,
    environment: String = "environment"
  ) = AgentNotifications.configure(
    context,
    JSONObject(
      mapOf(
        "enabled" to true,
        "scheme" to "fcode-dev",
        "environments" to JSONObject(mapOf(environment to label)),
        "addresses" to addresses?.let { JSONObject(mapOf(environment to JSONArray(it))) },
        "texts" to JSONObject(
          mapOf("approval" to "Approve it", "question" to "Answer it", "finished" to "It finished")
        ),
        "detailTexts" to JSONObject(
          mapOf(
            "approval" to "Needs your approval",
            "question" to "Has a question",
            "finished" to "Finished",
            "failed" to "Failed",
            "shortened" to "Shortened here"
          )
        ),
        "answerTexts" to texts?.let { JSONObject(it) }
      )
    ).toString()
  )

  private fun server(vararg replies: Pair<Int, String>?) =
    FakeServer(replies.toList()).also { servers += it }

  private fun seal(data: Map<String, String>, plaintext: String): Map<String, String> {
    val iv = ByteArray(12) { 9 }
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, iv))
    cipher.updateAAD(SealedAlert.additionalData(data).toByteArray())
    val sealed = iv + cipher.doFinal(plaintext.toByteArray())
    return data + ("sealed" to Base64.encodeToString(sealed, Base64.NO_WRAP))
  }

  private fun content(
    expiresAt: Long? = System.currentTimeMillis() + HOUR,
    cut: Boolean = false
  ) = JSONObject()
    .put("v", 1)
    .put("project", "fcode")
    .put("title", "Fix the tests")
    .put("detail", "git push\nrm -rf build")
    .apply {
      if (cut) put("detailCut", true)
      if (expiresAt != null) {
        put(
          "answer",
          JSONObject()
            .put("allow", "allow-token")
            .put("decline", "decline-token")
            .put("expiresAt", expiresAt)
        )
      }
    }
    .toString()

  private fun approve(
    alertId: String = "alert",
    plaintext: String = content(),
    kind: String = "approval"
  ) = receive(seal(message(alertId, kind = kind), plaintext))

  private fun shown() = manager.activeNotifications.single().notification

  private fun Notification.text(name: String) = extras.getCharSequence(name)?.toString()

  private fun Notification.buttons() = actions?.map { it.title.toString() }.orEmpty()

  private fun intentOf(notification: Notification, button: Int) =
    shadowOf(notification.actions[button].actionIntent).savedIntent

  private fun press(button: Int = 0, notification: Notification = shown()) =
    PhoneAlerts.press(context, intentOf(notification, button))

  private fun assertGeneric() {
    val alert = shown()
    assertEquals("Approve it", alert.text(Notification.EXTRA_TITLE))
    assertNull(alert.text(Notification.EXTRA_BIG_TEXT))
    assertEquals(emptyList<String>(), alert.buttons())
    manager.cancelAll()
  }

  private fun keyguard() = shadowOf(context.getSystemService(KeyguardManager::class.java))

  @Test
  fun opensTheSharedVector() {
    val vector = JSONObject(
      File("../../../../../packages/contracts/src/phoneNotificationSealed.vector.json").readText()
    )
    val fields = vector.getJSONObject("data")
    val data = fields.keys().asSequence().associateWith { fields.getString(it) } +
      ("sealed" to vector.getString("sealed"))
    val vectorKey = Base64.decode(vector.getString("key"), Base64.URL_SAFE)
    assertEquals(vector.getString("aad"), SealedAlert.additionalData(data))
    val opened = SealedAlert.open(vectorKey, data)!!
    assertEquals("fcode", opened.project)
    assertEquals("Fix the tests 🧪", opened.title)
    assertEquals("git push origin main\nrm -rf \"build\"", opened.detail)
    assertEquals("allow-token", opened.answer!!.allow)
    assertEquals("decline-token", opened.answer!!.decline)
    assertEquals(1800014400000, opened.answer!!.expiresAt)
  }

  @Test
  fun authenticatesAwkwardIdsAsJsonStringifyWroteThem() {
    val data = mapOf(
      "kind" to "approval",
      "environmentId" to "env \"q\" \\ / %2F é 🧪",
      "threadId" to "thr/ead\n\t\u0001\u007f ",
      "alertId" to "ab\ud800",
      "sentAt" to "1800000000000",
      // Sealed by node, as the server does it.
      "sealed" to "BwcHBwcHBwcHBwcHdEjQflU++9ay9Gfs5XPOueAr5gTpheU7g3916UZpy531TgUpf9YhfQA="
    )
    assertEquals(
      "[\"approval\",\"env \\\"q\\\" \\\\ / %2F é 🧪\",\"thr/ead\\n\\t\\u0001\u007f \"," +
        "\"ab\\ud800\",\"1800000000000\"]",
      SealedAlert.additionalData(data)
    )
    assertEquals("Awkward", SealedAlert.open(key, data)?.title)
  }

  @Test
  fun showsTheGenericTextWhenTheDetailsCannotBeOpened() {
    val sealed = seal(message("tampered"), content())
    val bytes = Base64.decode(sealed.getValue("sealed"), Base64.DEFAULT)
    bytes[20] = (bytes[20] + 1).toByte()
    receive(sealed + ("sealed" to Base64.encodeToString(bytes, Base64.NO_WRAP)))
    assertGeneric()
    receive(seal(message("moved"), content()) + ("threadId" to "another"))
    assertGeneric()
    approve("version", plaintext = JSONObject(content()).put("v", 2).toString())
    assertGeneric()
    receive(message("unsealed"))
    assertGeneric()
    PhoneNotificationKeys.write(context, "environment", ByteArray(32))
    approve("wrong-key")
    assertGeneric()
    PhoneNotificationKeys.keepOnly(context, emptyList())
    approve("no-key")
    assertGeneric()
  }

  @Test
  fun saysWhatItIsAboutAndHidesItOnTheLockScreen() {
    phone(label = "Desk")
    approve(plaintext = content(cut = true))
    val alert = shown()
    assertEquals("Fix the tests", alert.text(Notification.EXTRA_TITLE))
    assertEquals("Needs your approval · fcode · Desk", alert.text(Notification.EXTRA_TEXT))
    assertEquals(
      "Needs your approval · fcode · Desk\n\nShortened here\n\ngit push\nrm -rf build",
      alert.text(Notification.EXTRA_BIG_TEXT)
    )
    assertEquals(Notification.VISIBILITY_PRIVATE, alert.visibility)
    val public = alert.publicVersion
    assertEquals("Approve it", public.text(Notification.EXTRA_TITLE))
    assertEquals("Desk", public.text(Notification.EXTRA_TEXT))
    assertNull(public.text(Notification.EXTRA_BIG_TEXT))
    assertEquals(emptyList<String>(), public.buttons())
    assertEquals(
      "fcode-dev://threads/environment/thread",
      shadowOf(alert.contentIntent).savedIntent.dataString
    )
    assertEquals(listOf("say allow", "say decline"), alert.buttons())
    if (Build.VERSION.SDK_INT >= 31) {
      assertTrue(alert.actions.all { it.isAuthenticationRequired })
    }
    val stored = context.getSharedPreferences("t3-agent-notifications", 0).all.toString()
    assertFalse(stored.contains("token"))
    assertFalse(stored.contains("Fix the tests"))
  }

  @Test
  fun offersNoButtonsUnlessItCanAnswer() {
    approve("no-answer", plaintext = content(expiresAt = null))
    assertEquals(emptyList<String>(), shown().buttons())
    manager.cancelAll()
    approve("question", kind = "question")
    assertEquals(emptyList<String>(), shown().buttons())
    manager.cancelAll()
    approve("expired", plaintext = content(expiresAt = System.currentTimeMillis() - 1))
    assertEquals(emptyList<String>(), shown().buttons())
    manager.cancelAll()
    phone(addresses = null)
    approve("no-address")
    assertEquals(emptyList<String>(), shown().buttons())
    manager.cancelAll()
    phone(addresses = listOf("ws://desk"))
    approve("not-http")
    assertEquals(emptyList<String>(), shown().buttons())
    manager.cancelAll()
    phone(texts = answerTexts - "locked")
    approve("missing-text")
    assertEquals(emptyList<String>(), shown().buttons())
    assertEquals("Fix the tests", shown().text(Notification.EXTRA_TITLE))
  }

  @Test
  fun leavesTheButtonsOutBeforeAndroid12WhileASecureLockIsOn() {
    keyguard().setIsDeviceSecure(true)
    approve()
    assertEquals(if (Build.VERSION.SDK_INT >= 31) 2 else 0, shown().buttons().size)
  }

  @Test
  fun refusesAPressOnALockedPhone() {
    val server = server(result("allowed"))
    phone(addresses = listOf(server.url))
    approve()
    keyguard().setIsDeviceLocked(true)
    press()!!()
    assertEquals("say locked", shown().text(Notification.EXTRA_TEXT))
    assertEquals(2, shown().buttons().size)
    assertTrue(server.requests.isEmpty())
  }

  @Test
  fun answersAPressThatArrivesJustBeforeTheUnlockIsReported() {
    val server = server(result("already_answered"))
    phone(addresses = listOf(server.url))
    approve()
    keyguard().setIsDeviceLocked(true)
    val send = press()!!
    val unlock = thread {
      Thread.sleep(200)
      keyguard().setIsDeviceLocked(false)
    }
    send()
    unlock.join()
    assertEquals("say already_answered", shown().text(Notification.EXTRA_TEXT))
    assertEquals(1, server.requests.size)
  }

  @Test
  fun collidingHashCodesAnswerTheirOwnRequest() {
    assertEquals("Aa".hashCode(), "BB".hashCode())
    approve("Aa")
    approve("BB", plaintext = content().replace("allow-token", "other-token"))
    assertEquals(2, manager.activeNotifications.size)
    val (first, second) = manager.activeNotifications.map { it.notification }
    assertNotEquals(intentOf(first, 0).dataString, intentOf(second, 0).dataString)
    assertNotEquals(intentOf(first, 0).dataString, intentOf(first, 1).dataString)
    assertNotEquals(
      intentOf(first, 0).getBundleExtra("alert")!!.getString("allow"),
      intentOf(second, 0).getBundleExtra("alert")!!.getString("allow")
    )
  }

  @Test
  fun sendsTheTokenOfThePressedButtonInTheBodyOnly() {
    val server = server(result("declined"))
    phone(addresses = listOf("${server.url}/"))
    approve()
    val send = press(button = 1)!!
    assertEquals("say sending", shown().text(Notification.EXTRA_TEXT))
    assertEquals(emptyList<String>(), shown().buttons())
    send()
    val (request, body) = server.requests.single()
    assertEquals("POST /api/phone-notifications/answer HTTP/1.1", request)
    assertEquals("decline-token", JSONObject(body).getString("token"))
    if (Build.VERSION.SDK_INT >= 26) {
      assertEquals("say declined", shown().text(Notification.EXTRA_TEXT))
      assertTrue(shown().timeoutAfter > 0)
    } else {
      assertTrue(manager.activeNotifications.isEmpty())
    }
    assertTrue(
      shadowOf(context.getSystemService(AlarmManager::class.java)).scheduledAlarms.isEmpty()
    )
  }

  @Test
  fun saysWhyARequestCannotBeAnsweredAnyMore() {
    for (value in listOf("already_answered", "expired", "changed", "not_allowed")) {
      val server = server(result(value))
      phone(addresses = listOf(server.url))
      approve(value)
      press()!!()
      assertEquals("say $value", shown().text(Notification.EXTRA_TEXT))
      assertEquals(emptyList<String>(), shown().buttons())
      assertEquals(
        "fcode-dev://threads/environment/thread",
        shadowOf(shown().contentIntent).savedIntent.dataString
      )
      manager.cancelAll()
    }
  }

  @Test
  fun givesTheButtonsBackWhenNothingWasAnswered() {
    val server = server(result("failed", status = 400), result("allowed"))
    phone(addresses = listOf(server.url))
    approve()
    press()!!()
    assertEquals("say failed", shown().text(Notification.EXTRA_TEXT))
    assertEquals(listOf("say allow", "say decline"), shown().buttons())
    assertTrue(shown().text(Notification.EXTRA_BIG_TEXT)!!.contains("rm -rf build"))
    press()!!()
    assertEquals(2, server.requests.size)
  }

  @Test
  fun doesNotBelieveAnyOtherReply() {
    val wrong = listOf(
      404 to "not found",
      200 to "<html>Sign in to this network</html>",
      200 to "{\"result\":\"allowed\"}",
      200 to "{\"type\":\"$REPLY\",\"result\":\"yes\"}",
      200 to "{\"type\":\"$REPLY\",\"result\":\"allowed\",\"pad\":\"${"x".repeat(2000)}\"}",
      201 to result("allowed").second,
      302 to ""
    )
    for (reply in wrong) {
      val server = server(reply)
      assertEquals("unreachable", PhoneApprovalClient.answer(listOf(server.url), "token"))
    }
    assertEquals("unreachable", PhoneApprovalClient.answer(listOf("http://127.0.0.1:1"), "token"))
  }

  @Test
  fun triesTheNextAddress() {
    val wrong = server(404 to "not found")
    val right = server(result("allowed"))
    val addresses = listOf("http://127.0.0.1:1", wrong.url, right.url)
    assertEquals("allowed", PhoneApprovalClient.answer(addresses, "token"))
    assertEquals(1, wrong.requests.size)
    assertEquals(1, right.requests.size)
  }

  @Test
  fun takesOnePressWhileThePhoneUnlocks() {
    val server = server(result("failed"))
    phone(addresses = listOf(server.url))
    approve()
    val alert = shown()
    keyguard().setIsDeviceLocked(true)
    val send = press(button = 1, notification = alert)!!
    assertNull(press(button = 0, notification = alert))
    keyguard().setIsDeviceLocked(false)
    send()
    assertEquals("decline-token", JSONObject(server.requests.single().second).getString("token"))
    // The user may still press again.
    press()!!()
    assertEquals(2, server.requests.size)
  }

  @Test
  fun sendsNothingWithNoTimeLeft() {
    val server = server(result("allowed"))
    assertEquals("unreachable", PhoneApprovalClient.answer(listOf(server.url), "token", 0))
    assertTrue(server.requests.isEmpty())
  }

  @Test
  fun leavesAnAddressThatAcceptsAndNeverReplies() {
    ServerSocket(0, 10, InetAddress.getByName("127.0.0.1")).use { silent ->
      val right = server(result("allowed"))
      val addresses = listOf("http://127.0.0.1:${silent.localPort}", right.url)
      assertEquals("allowed", PhoneApprovalClient.answer(addresses, "token"))
    }
  }

  @Test
  fun doesNotClaimAFailureWhenTheReplyWasLost() {
    val dropped = server(null)
    assertEquals("unconfirmed", PhoneApprovalClient.answer(listOf(dropped.url), "token"))
    val broken = server(502 to "bad gateway")
    assertEquals("unconfirmed", PhoneApprovalClient.answer(listOf(broken.url), "token"))
    phone(addresses = listOf(dropped.url))
    approve()
    press()!!()
    assertEquals("say unconfirmed", shown().text(Notification.EXTRA_TEXT))
    assertEquals(2, shown().buttons().size)
  }

  @Test
  fun givesUpAtTheDeadline() {
    val silent = ServerSocket(0, 10, InetAddress.getByName("127.0.0.1"))
    silent.use {
      val url = "http://127.0.0.1:${it.localPort}"
      val started = System.nanoTime()
      assertEquals("unconfirmed", PhoneApprovalClient.answer(listOf(url), "token", totalMs = 500))
      assertTrue(System.nanoTime() - started < 3_000_000_000)
    }
  }

  @Test
  fun sendsOnceForADoublePress() {
    val server = server(result("already_answered"))
    phone(addresses = listOf(server.url))
    approve()
    val alert = shown()
    val send = press(notification = alert)!!
    assertNull(press(notification = alert))
    assertNull(press(button = 1, notification = alert))
    send()
    assertNull(press(notification = alert))
    assertEquals(1, server.requests.size)
  }

  @Test
  fun aSwipedAwayAlertReturnsOnlyForAFailure() {
    val server = server(result("allowed"), result("failed"))
    phone(addresses = listOf(server.url))
    approve("succeeds")
    val success = press()!!
    manager.cancelAll()
    success()
    assertTrue(manager.activeNotifications.isEmpty())
    approve("fails")
    val failure = press()!!
    manager.cancelAll()
    failure()
    assertEquals("say failed", shown().text(Notification.EXTRA_TEXT))
  }

  @Test
  fun aPressAfterExpirySendsNothing() {
    val server = server(result("allowed"))
    phone(addresses = listOf(server.url))
    approve()
    val later = System.currentTimeMillis() + 2 * HOUR
    assertNull(PhoneAlerts.press(context, intentOf(shown(), 0), now = later))
    assertEquals("say expired", shown().text(Notification.EXTRA_TEXT))
    assertEquals(emptyList<String>(), shown().buttons())
    assertTrue(server.requests.isEmpty())
  }

  @Test
  fun doesNotStayOnSendingWhenTheProcessDies() {
    approve()
    press()
    val alarm = shadowOf(context.getSystemService(AlarmManager::class.java)).scheduledAlarms.single()
    val timeout = shadowOf(alarm.operation).savedIntent
    assertNull(timeout.getBundleExtra("alert")!!.getString("allow"))
    PhoneAlerts.timedOut(context, timeout)
    assertEquals("say unconfirmed", shown().text(Notification.EXTRA_TEXT))
    assertEquals(emptyList<String>(), shown().buttons())
    // A later alarm leaves whatever replaced "Sending…" alone.
    manager.cancelAll()
    PhoneAlerts.timedOut(context, timeout)
    assertTrue(manager.activeNotifications.isEmpty())
  }

  @Test
  fun keepsOneKeyPerServerAndReplacesADamagedFile() {
    val made = PhoneNotificationKeys.keyFor(context, "other")
    assertTrue(Regex("^[A-Za-z0-9_-]{43}$").matches(made))
    assertEquals(made, PhoneNotificationKeys.keyFor(context, "other"))
    val directory = File(context.noBackupFilesDir, "t3-notification-keys")
    assertEquals(2, directory.listFiles()!!.size)
    directory.listFiles()!!.forEach { it.writeText("short") }
    assertNull(PhoneNotificationKeys.read(context, "other"))
    assertNotEquals(made, PhoneNotificationKeys.keyFor(context, "other"))
    PhoneNotificationKeys.write(context, "environment", key)
    PhoneNotificationKeys.keepOnly(context, listOf("environment"))
    assertNull(PhoneNotificationKeys.read(context, "other"))
    assertArrayEquals(key, PhoneNotificationKeys.read(context, "environment"))
  }
}
