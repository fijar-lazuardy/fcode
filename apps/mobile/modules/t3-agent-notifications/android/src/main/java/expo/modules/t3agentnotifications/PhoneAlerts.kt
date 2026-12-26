package expo.modules.t3agentnotifications

import android.app.AlarmManager
import android.app.KeyguardManager
import android.app.Notification
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.core.app.NotificationCompat
import kotlin.concurrent.thread
import org.json.JSONObject

/** A press of Allow once or Decline on a notification. */
class AgentApprovalReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    val send = PhoneAlerts.press(context.applicationContext, intent) ?: return
    val pending = goAsync()
    thread {
      try {
        send()
      } finally {
        pending?.finish()
      }
    }
  }
}

/** Replaces "Sending…" when the process died before the server's reply. */
class AgentApprovalTimeoutReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    PhoneAlerts.timedOut(context, intent)
  }
}

/** One thread's alert with its text opened, as carried in the intents of its buttons. */
internal data class ThreadAlert(
  val environmentId: String,
  val alertId: String,
  val channel: String,
  val path: String,
  val title: String,
  /** What happened, the project and the server. */
  val line: String,
  /** The command or question, after a note when it was shortened. */
  val detail: String,
  val publicTitle: String,
  val publicText: String,
  /** The one-use tokens. They are kept nowhere but in memory and intent extras. */
  val allow: String?,
  val decline: String?,
  val expiresAt: Long
) {
  fun toBundle() = Bundle().apply {
    putString("environmentId", environmentId)
    putString("alertId", alertId)
    putString("channel", channel)
    putString("path", path)
    putString("title", title)
    putString("line", line)
    putString("detail", detail)
    putString("publicTitle", publicTitle)
    putString("publicText", publicText)
    putString("allow", allow)
    putString("decline", decline)
    putLong("expiresAt", expiresAt)
  }

  companion object {
    fun from(bundle: Bundle) = ThreadAlert(
      environmentId = bundle.getString("environmentId").orEmpty(),
      alertId = bundle.getString("alertId").orEmpty(),
      channel = bundle.getString("channel").orEmpty(),
      path = bundle.getString("path").orEmpty(),
      title = bundle.getString("title").orEmpty(),
      line = bundle.getString("line").orEmpty(),
      detail = bundle.getString("detail").orEmpty(),
      publicTitle = bundle.getString("publicTitle").orEmpty(),
      publicText = bundle.getString("publicText").orEmpty(),
      allow = bundle.getString("allow"),
      decline = bundle.getString("decline"),
      expiresAt = bundle.getLong("expiresAt")
    )
  }
}

/** Alerts that say what they are about, and the answers given from their buttons. */
internal object PhoneAlerts {
  private const val ALERT_EXTRA = "alert"
  private const val DECISION_EXTRA = "decision"
  private const val SENDING_EXTRA = "t3.sending"
  private const val ALLOW = "allow"
  private const val DECLINE = "decline"
  private const val SENDING_LIMIT_MS = 30_000L
  private const val RESULT_LIFETIME_MS = 8_000L
  private const val UNLOCK_WAIT_MS = 2_000L
  private const val UNLOCK_CHECK_MS = 50L

  private val ANSWER_TEXTS = listOf(
    ALLOW, DECLINE, "sending", "allowed", "declined", "already_answered", "expired", "changed",
    "not_allowed", "failed", "unreachable", "unconfirmed", "locked"
  )

  // In memory only: a second press can be delivered before the first has removed the buttons.
  private val sending = mutableSetOf<String>()
  private val settled = mutableSetOf<String>()

  @Synchronized
  fun post(context: Context, alert: ThreadAlert) {
    show(context, alert, note = null, buttons = true)
  }

  /** Returns the blocking send, to run off the main thread, when there is something to send. */
  @Synchronized
  fun press(
    context: Context,
    intent: Intent,
    now: Long = System.currentTimeMillis(),
    unlockWaitedMs: Long? = null
  ): (() -> Unit)? {
    val alert = ThreadAlert.from(intent.getBundleExtra(ALERT_EXTRA) ?: return null)
    val decision = intent.getStringExtra(DECISION_EXTRA)
    val token = when (decision) {
      ALLOW -> alert.allow
      DECLINE -> alert.decline
      else -> null
    } ?: return null
    val key = AgentNotifications.alertTag(alert.alertId)
    if (key in sending || key in settled) return null
    val config = AgentNotifications.config(context) ?: return null
    val texts = config.optJSONObject("answerTexts") ?: return null
    if (alert.expiresAt <= now) {
      settled += key
      show(context, alert, texts.optString("expired"), buttons = false)
      return null
    }
    if (keyguard(context).isDeviceLocked) {
      // Android delivers the press as the user unlocks, a moment before it reports the unlock.
      if (unlockWaitedMs == null) {
        // Taken already, so a second press during the wait cannot follow this one on its own.
        sending += key
        return { resume(context, intent, key, awaitUnlock(context))?.invoke() }
      }
      show(context, alert, texts.optString("locked"), buttons = true)
      return null
    }
    val addresses = addresses(config, alert.environmentId)
    sending += key
    show(context, alert, texts.optString("sending"), buttons = false, isSending = true)
    alarms(context).setAndAllowWhileIdle(
      AlarmManager.RTC_WAKEUP,
      now + SENDING_LIMIT_MS,
      timeoutIntent(context, alert)
    )
    return {
      var result = "unconfirmed"
      try {
        result = PhoneApprovalClient.answer(
          addresses,
          token,
          PhoneApprovalClient.TOTAL_MS - (unlockWaitedMs ?: 0)
        )
      } finally {
        finish(context, alert, result)
      }
    }
  }

  @Synchronized
  private fun resume(context: Context, intent: Intent, key: String, waitedMs: Long): (() -> Unit)? {
    sending -= key
    return press(context, intent, unlockWaitedMs = waitedMs)
  }

  /** Bounded, since the press and the answer share the few seconds a receiver may run. */
  private fun awaitUnlock(context: Context): Long {
    val start = System.nanoTime()
    var waited = 0L
    while (waited < UNLOCK_WAIT_MS && keyguard(context).isDeviceLocked) {
      Thread.sleep(UNLOCK_CHECK_MS)
      waited = (System.nanoTime() - start) / 1_000_000
    }
    return waited
  }

  @Synchronized
  private fun finish(context: Context, alert: ThreadAlert, result: String) {
    val key = AgentNotifications.alertTag(alert.alertId)
    sending -= key
    alarms(context).cancel(timeoutIntent(context, alert))
    val texts = AgentNotifications.config(context)?.optJSONObject("answerTexts") ?: return
    val note = texts.optString(result)
    when (result) {
      "allowed", "declined" -> {
        settled += key
        // Swiped away while sending: a success is not worth bringing it back.
        if (active(context, alert) == null) return
        if (Build.VERSION.SDK_INT >= 26) {
          show(context, alert, note, buttons = false, lifetimeMs = RESULT_LIFETIME_MS)
        } else {
          AgentNotifications.manager(context).cancel(key, alert.alertId.hashCode())
        }
      }
      "failed", "unreachable", "unconfirmed" -> show(context, alert, note, buttons = true)
      else -> {
        settled += key
        show(context, alert, note, buttons = false)
      }
    }
  }

  @Synchronized
  fun timedOut(context: Context, intent: Intent) {
    val alert = ThreadAlert.from(intent.getBundleExtra(ALERT_EXTRA) ?: return)
    if (active(context, alert)?.extras?.getBoolean(SENDING_EXTRA) != true) return
    val texts = AgentNotifications.config(context)?.optJSONObject("answerTexts") ?: return
    show(context, alert, texts.optString("unconfirmed"), buttons = false)
  }

  internal fun forgetPresses() {
    sending.clear()
    settled.clear()
  }

  private fun show(
    context: Context,
    alert: ThreadAlert,
    note: String?,
    buttons: Boolean,
    isSending: Boolean = false,
    lifetimeMs: Long? = null
  ) {
    val config = AgentNotifications.config(context) ?: return
    val id = alert.alertId.hashCode()
    val open = AgentNotifications.contentIntent(context, config.optString("scheme"), alert.path, id)
    val offered = buttons && offersButtons(context, config, alert)
    val about = listOf(alert.line, alert.detail).filter { it.isNotEmpty() }.joinToString("\n\n")
    val expanded = when {
      note == null -> about
      offered -> "$note\n\n$about"
      else -> "$note\n${alert.line}"
    }
    val builder = AgentNotifications.base(context, alert.channel)
      .setContentTitle(alert.title)
      .setContentText(note ?: alert.line)
      .setStyle(NotificationCompat.BigTextStyle().bigText(expanded))
      .setAutoCancel(true)
      .setContentIntent(open)
      .setOnlyAlertOnce(note != null)
      .setPublicVersion(
        AgentNotifications.base(context, alert.channel)
          .setContentTitle(alert.publicTitle)
          .setContentText(alert.publicText.ifEmpty { null })
          .setContentIntent(open)
          .build()
      )
    if (isSending) builder.addExtras(Bundle().apply { putBoolean(SENDING_EXTRA, true) })
    if (lifetimeMs != null) builder.setTimeoutAfter(lifetimeMs)
    if (offered) {
      val texts = config.getJSONObject("answerTexts")
      for (decision in listOf(ALLOW, DECLINE)) {
        builder.addAction(
          NotificationCompat.Action.Builder(
            0,
            texts.getString(decision),
            pressIntent(context, alert, decision)
          ).setAuthenticationRequired(true).build()
        )
      }
    }
    AgentNotifications.manager(context)
      .notify(AgentNotifications.alertTag(alert.alertId), id, builder.build())
  }

  private fun offersButtons(context: Context, config: JSONObject, alert: ThreadAlert): Boolean {
    if (alert.allow == null || alert.decline == null) return false
    if (alert.expiresAt <= System.currentTimeMillis()) return false
    if (addresses(config, alert.environmentId).isEmpty()) return false
    val texts = config.optJSONObject("answerTexts") ?: return false
    if (ANSWER_TEXTS.any { texts.optString(it).isEmpty() }) return false
    // Before Android 12 a button cannot ask for the phone to be unlocked first.
    return Build.VERSION.SDK_INT >= 31 || !keyguard(context).isDeviceSecure
  }

  private fun addresses(config: JSONObject, environmentId: String): List<String> {
    if (!config.optBoolean("enabled")) return emptyList()
    val list = config.optJSONObject("addresses")?.optJSONArray(environmentId) ?: return emptyList()
    return (0 until list.length()).map { list.optString(it) }.filter {
      it.startsWith("http://") || it.startsWith("https://")
    }
  }

  // Request codes come from hashes that may collide, so the data URI tells intents apart.
  private fun intentData(alert: ThreadAlert, action: String) = Uri.parse(
    "t3-answer://${Uri.encode(alert.environmentId)}/${Uri.encode(alert.alertId)}/$action"
  )

  private fun pressIntent(context: Context, alert: ThreadAlert, decision: String) =
    PendingIntent.getBroadcast(
      context,
      alert.alertId.hashCode(),
      Intent(context, AgentApprovalReceiver::class.java)
        .setData(intentData(alert, decision))
        .putExtra(ALERT_EXTRA, alert.toBundle())
        .putExtra(DECISION_EXTRA, decision),
      PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
    )

  private fun timeoutIntent(context: Context, alert: ThreadAlert) = PendingIntent.getBroadcast(
    context,
    alert.alertId.hashCode(),
    Intent(context, AgentApprovalTimeoutReceiver::class.java)
      .setData(intentData(alert, "timeout"))
      .putExtra(ALERT_EXTRA, alert.copy(allow = null, decline = null).toBundle()),
    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
  )

  private fun active(context: Context, alert: ThreadAlert): Notification? {
    val tag = AgentNotifications.alertTag(alert.alertId)
    return AgentNotifications.manager(context).activeNotifications
      .firstOrNull { it.tag == tag && it.id == alert.alertId.hashCode() }
      ?.notification
  }

  private fun keyguard(context: Context) = context.getSystemService(KeyguardManager::class.java)

  private fun alarms(context: Context) = context.getSystemService(AlarmManager::class.java)
}
