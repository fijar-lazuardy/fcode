package expo.modules.t3agentnotifications

import android.app.NotificationChannel
import android.app.Notification
import android.app.AlarmManager
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ProcessLifecycleOwner
import org.json.JSONObject

class AgentActivityDismissReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    AgentNotifications.dismiss(context)
  }
}

class AgentActivityExpiryReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    AgentNotifications.expire(context)
  }
}

/**
 * Posts agent notifications natively, so a Firebase message is handled while the app's
 * JavaScript is not running.
 */
object AgentNotifications {
  private const val STORE = "t3-agent-notifications"
  private const val CONFIG_KEY = "phoneConfig"
  private const val SEEN_KEY = "seenAlertsOrdered"
  private const val ACTIVITY_CHANNEL = "agent-activity"
  private const val NEEDS_YOU_CHANNEL = "agent-alerts"
  private const val FINISHED_CHANNEL = "agent-finished"
  private const val FAILED_CHANNEL = "agent-failed"
  private const val ACTIVITY_TAG = "t3-agent-activity"
  private const val ALERT_TAG = "t3-agent-alert"
  private const val ACTIVITY_ID = 73001
  private const val SHOWCASE_LIFETIME_MS = 2 * 60 * 60 * 1000L
  private const val MAX_LIFETIME_MS = 24 * 60 * 60 * 1000L

  // The server's Firebase time-to-live, plus the clocks of the two machines disagreeing.
  private const val NEEDS_YOU_TTL_MS = 4 * 60 * 60 * 1000L
  private const val OUTCOME_TTL_MS = 60 * 60 * 1000L
  private const val CLOCK_SKEW_MS = 10 * 60 * 1000L

  /** The choices, known servers and translated texts, as JavaScript last handed them over. */
  @Synchronized
  fun configure(context: Context, config: String) {
    prefs(context).edit().putString(CONFIG_KEY, config).apply()
    if (JSONObject(config).optBoolean("enabled")) channels(context)
  }

  @Volatile private var threadOnScreen: String? = null

  fun setThreadOnScreen(path: String?) {
    threadOnScreen = path
  }

  @Synchronized
  fun dismiss(context: Context) {
    cancelActivity(context)
  }

  @Synchronized
  fun expire(context: Context, now: Long = System.currentTimeMillis()) {
    val expiresAt = prefs(context).getLong("expiresAt", 0)
    // An already-dispatched alarm must not remove a newer run's card.
    if (expiresAt > 0 && expiresAt <= now) cancelActivity(context)
  }

  /** One data-only Firebase message from a paired server. */
  @Synchronized
  fun receive(
    context: Context,
    data: Map<String, String>,
    now: Long = System.currentTimeMillis()
  ) {
    val prefs = prefs(context)
    val config = config(context) ?: return
    if (!config.optBoolean("enabled")) return
    val environmentId = data["environmentId"] ?: return
    val environments = config.optJSONObject("environments") ?: return
    if (!environments.has(environmentId)) return
    val kind = data["kind"] ?: return
    val (channel, choice) = when (kind) {
      "approval", "question" -> NEEDS_YOU_CHANNEL to "needsYou"
      "finished" -> FINISHED_CHANNEL to "finished"
      "failed" -> FAILED_CHANNEL to "failed"
      "test" -> NEEDS_YOU_CHANNEL to null
      else -> return
    }
    // A server that was unreachable when a kind was switched off keeps sending it.
    if (choice != null && config.optJSONObject("kinds")?.optBoolean(choice, true) == false) return
    val sentAt = data["sentAt"]?.toLongOrNull() ?: return
    val ttl = if (channel == NEEDS_YOU_CHANNEL) NEEDS_YOU_TTL_MS else OUTCOME_TTL_MS
    if (now - sentAt > ttl + CLOCK_SKEW_MS) return
    val alertId = data["alertId"] ?: return
    val threadId = data["threadId"]
    if (threadId == null && kind != "test") return
    // Not consumed while Android would drop it, so a resend after permission is granted shows.
    if (!NotificationManagerCompat.from(context).areNotificationsEnabled()) return
    val seen = prefs.getString(SEEN_KEY, null)?.split('\n').orEmpty()
    if (alertId in seen) return
    // Consume suppressed alerts too, so a retry cannot resurface them.
    prefs.edit().putString(SEEN_KEY, (seen.takeLast(63) + alertId).joinToString("\n")).apply()
    if (threadId != null && isOnScreen(environmentId, threadId)) return
    val text = config.optJSONObject("texts")?.optString(kind).orEmpty()
    if (text.isEmpty()) return
    channels(context)
    val server = environments.optString(environmentId)
    val path = threadId?.let { "/threads/${Uri.encode(environmentId)}/${Uri.encode(it)}" }
    val content = if (path == null || kind == "test") {
      null
    } else {
      PhoneNotificationKeys.read(context, environmentId)?.let { SealedAlert.open(it, data) }
    }
    val detailTexts = config.optJSONObject("detailTexts")
    val happened = detailTexts?.optString(kind).orEmpty()
    if (content == null || path == null || happened.isEmpty()) {
      postAlert(context, config.optString("scheme"), channel, alertId, text, server, path)
      return
    }
    val answer = content.answer?.takeIf { kind == "approval" }
    val shortened =
      if (content.detailCut) detailTexts?.optString("shortened").orEmpty() else ""
    PhoneAlerts.post(
      context,
      ThreadAlert(
        environmentId = environmentId,
        alertId = alertId,
        channel = channel,
        path = path,
        title = content.title.ifEmpty { text },
        line = listOf(happened, content.project, server)
          .filter { it.isNotEmpty() }
          .joinToString(" · "),
        detail = listOf(shortened, content.detail).filter { it.isNotEmpty() }.joinToString("\n\n"),
        publicTitle = text,
        publicText = server,
        allow = answer?.allow,
        decline = answer?.decline,
        expiresAt = answer?.expiresAt ?: 0
      )
    )
  }

  // Alert ids are hashes of their own, so two alerts never share a tag and a number.
  internal fun alertTag(alertId: String) = "$ALERT_TAG/$alertId"

  // The app's path and the message encode ids differently, so compare them decoded.
  private fun isOnScreen(environmentId: String, threadId: String): Boolean {
    val resumed = ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(
      Lifecycle.State.RESUMED
    )
    return resumed && threadOnScreen?.split('/')?.map(Uri::decode) ==
      listOf("", "threads", environmentId, threadId)
  }

  private fun postAlert(
    context: Context,
    scheme: String,
    channel: String,
    alertId: String,
    title: String,
    body: String,
    path: String?
  ) {
    val id = alertId.hashCode()
    val builder = base(context, channel)
      .setContentTitle(title.take(120))
      .setAutoCancel(true)
      .setContentIntent(contentIntent(context, scheme, path, id))
    if (body.isNotEmpty()) builder.setContentText(body.take(120))
    manager(context).notify(alertTag(alertId), id, builder.build())
  }

  /** Renders the showcase capture's staged notifications, past every check on a real message. */
  @Synchronized
  fun showcase(context: Context, scheme: String, data: Map<String, String>) {
    channels(context)
    data["alert_id"]?.let {
      postAlert(
        context,
        scheme,
        NEEDS_YOU_CHANNEL,
        it,
        data["alert_title"].orEmpty(),
        data["alert_body"].orEmpty(),
        data["alert_path"]
      )
    }
    showActivity(context, scheme, data, data["active"] == "true", SHOWCASE_LIFETIME_MS)
  }

  private fun showActivity(
    context: Context,
    scheme: String,
    data: Map<String, String>,
    active: Boolean,
    lifetimeMs: Long
  ) {
    val remainingMs = lifetimeMs.coerceAtMost(MAX_LIFETIME_MS)
    if (Build.VERSION.SDK_INT >= 26) {
      manager(context).createNotificationChannel(
        NotificationChannel(
          ACTIVITY_CHANNEL,
          "Ongoing agent activity",
          NotificationManager.IMPORTANCE_LOW
        )
      )
    }
    val dismissIntent = PendingIntent.getBroadcast(
      context,
      ACTIVITY_ID,
      Intent(context, AgentActivityDismissReceiver::class.java),
      PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
    )
    val presentation = ActivityPresentation(data, active)
    val openThread = contentIntent(context, scheme, data["activity_path"], ACTIVITY_ID)
    // Retained results still need Android's ongoing flag to remain promoted.
    val ongoing = active || Build.VERSION.SDK_INT >= 36
    val builder = base(context, ACTIVITY_CHANNEL)
      .setOngoing(ongoing).setOnlyAlertOnce(true).setSilent(true)
      .setTimeoutAfter(remainingMs)
      // Live Updates must remain uncolorized to qualify for promotion.
      .setColorized(false)
      .setRequestPromotedOngoing(ongoing)
      .setShortCriticalText(if (ongoing) presentation.chip else null)
      .setContentIntent(openThread)
      .setDeleteIntent(dismissIntent)
    presentation.applyTo(builder, context)
    val action = presentation.action
    if (action != null && openThread != null) builder.addAction(0, action, openThread)
    if (ongoing) builder.addAction(0, "Dismiss", dismissIntent)
    manager(context).notify(ACTIVITY_TAG, ACTIVITY_ID, builder.build())
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
      // Notification timeouts were added in API 26. One inexact alarm also
      // expires cards on Android 7, including when the app process has exited.
      // No exact-alarm permission, foreground service or periodic work needed.
      val expiresAt = System.currentTimeMillis() + remainingMs
      prefs(context).edit().putLong("expiresAt", expiresAt).apply()
      context.getSystemService(
        AlarmManager::class.java
      ).setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, expiresAt, expiryIntent(context))
    }
  }

  private fun expiryIntent(context: Context): PendingIntent = PendingIntent.getBroadcast(
    context,
    ACTIVITY_ID,
    Intent(context, AgentActivityExpiryReceiver::class.java),
    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
  )

  private fun cancelActivity(context: Context) {
    manager(context).cancel(ACTIVITY_TAG, ACTIVITY_ID)
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
      context.getSystemService(AlarmManager::class.java).cancel(expiryIntent(context))
      prefs(context).edit().remove("expiresAt").apply()
    }
  }

  internal fun manager(context: Context) = context.getSystemService(NotificationManager::class.java)

  private fun prefs(context: Context) =
    context.getSharedPreferences(STORE, Context.MODE_PRIVATE)

  internal fun config(context: Context): JSONObject? =
    prefs(context).getString(CONFIG_KEY, null)?.let(::JSONObject)

  private fun channels(context: Context) {
    if (Build.VERSION.SDK_INT >= 26) {
      val names = config(context)?.optJSONObject("channels")
      manager(context).createNotificationChannels(
        listOf(
          Triple(NEEDS_YOU_CHANNEL, "needsYou", "Needs you"),
          Triple(FINISHED_CHANNEL, "finished", "Finished"),
          Triple(FAILED_CHANNEL, "failed", "Failed")
        ).map { (id, key, fallback) ->
          val name = names?.optString(key).orEmpty().ifEmpty { fallback }
          NotificationChannel(id, name, NotificationManager.IMPORTANCE_HIGH)
        }
      )
    }
  }

  internal fun base(context: Context, channel: String): NotificationCompat.Builder {
    val alert = channel != ACTIVITY_CHANNEL
    return NotificationCompat.Builder(context, channel)
      .setPriority(
        if (alert) NotificationCompat.PRIORITY_HIGH else NotificationCompat.PRIORITY_LOW
      )
      .setDefaults(if (alert) Notification.DEFAULT_ALL else 0)
      .setSmallIcon(R.drawable.agent_activity_mark)
      .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
      .setShowWhen(false)
  }

  internal fun contentIntent(
    context: Context,
    scheme: String,
    path: String?,
    id: Int
  ): PendingIntent? {
    val threadPath = path?.takeIf { it.startsWith("/threads/") }
    val route = threadPath?.takeUnless { it.contains('?') || it.contains('#') }
    val intent = context.packageManager.getLaunchIntentForPackage(context.packageName)
      ?: return null
    // With no thread to open, the plain launcher intent only brings the app forward.
    if (route != null) intent.setAction(Intent.ACTION_VIEW).setData(Uri.parse("$scheme:/$route"))
    intent.addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
    return PendingIntent.getActivity(
      context,
      id,
      intent,
      PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
    )
  }
}
