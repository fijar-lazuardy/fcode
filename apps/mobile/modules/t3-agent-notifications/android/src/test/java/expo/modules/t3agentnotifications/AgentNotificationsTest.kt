package expo.modules.t3agentnotifications

import android.app.Activity
import android.app.AlarmManager
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.ProcessLifecycleOwner
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

private const val MINUTE = 60 * 1000L

abstract class AgentNotificationsFixture {
  protected lateinit var context: Application
  protected lateinit var manager: NotificationManager
  protected lateinit var lifecycle: LifecycleRegistry

  @Before
  fun setUp() {
    context = RuntimeEnvironment.getApplication()
    manager = context.getSystemService(NotificationManager::class.java)
    shadowOf(manager).setNotificationsEnabled(true)
    lifecycle = ProcessLifecycleOwner.get().lifecycle as LifecycleRegistry
    lifecycle.currentState = Lifecycle.State.CREATED

    val launcher = ComponentName(context, Activity::class.java)
    shadowOf(context.packageManager).addActivityIfNotPresent(launcher)
    shadowOf(context.packageManager).addIntentFilterForActivity(
      launcher,
      IntentFilter(Intent.ACTION_MAIN).apply {
        addCategory(Intent.CATEGORY_LAUNCHER)
      }
    )
    context.getSharedPreferences("t3-agent-notifications", Context.MODE_PRIVATE)
      .edit().clear().apply()
    manager.cancelAll()
    configure()
    AgentNotifications.setThreadOnScreen(null)
  }

  protected fun configure(
    enabled: Boolean = true,
    label: String = "",
    finished: Boolean = true
  ) = AgentNotifications.configure(
    context,
    JSONObject(
      mapOf(
        "enabled" to enabled,
        "scheme" to "fcode-dev",
        "environments" to JSONObject(mapOf("environment" to label)),
        "kinds" to JSONObject(
          mapOf("needsYou" to true, "finished" to finished, "failed" to true)
        ),
        "texts" to JSONObject(
          mapOf(
            "approval" to "Approve it",
            "question" to "Answer it",
            "finished" to "It finished",
            "failed" to "It failed",
            "test" to "It works"
          )
        ),
        "channels" to JSONObject(mapOf("needsYou" to "Braucht dich"))
      )
    ).toString()
  )

  protected fun message(
    alertId: String,
    kind: String = "approval",
    threadId: String? = "thread",
    age: Long = 0
  ) = listOfNotNull(
    "kind" to kind,
    "environmentId" to "environment",
    threadId?.let { "threadId" to it },
    "alertId" to alertId,
    "sentAt" to (System.currentTimeMillis() - age).toString()
  ).toMap()

  protected fun receive(data: Map<String, String>) = AgentNotifications.receive(context, data)

  protected fun titles() = manager.activeNotifications.map {
    it.notification.extras.getString(Notification.EXTRA_TITLE)
  }
}

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [24, 26, 33, 36], manifest = Config.NONE)
class AgentMessageTest : AgentNotificationsFixture() {
  private fun link() =
    shadowOf(manager.activeNotifications.single().notification.contentIntent).savedIntent.dataString

  @Test
  fun postsTheKindsOwnTextAndLinksToTheThread() {
    receive(message("a", threadId = "provider:thread/1"))
    val alert = manager.activeNotifications.single().notification
    assertEquals("Approve it", alert.extras.getString(Notification.EXTRA_TITLE))
    assertEquals(null, alert.extras.getString(Notification.EXTRA_TEXT))
    assertEquals("fcode-dev://threads/environment/provider%3Athread%2F1", link())
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
      val channel = manager.getNotificationChannel(alert.channelId)
      assertEquals("Braucht dich", channel.name)
      assertEquals(NotificationManager.IMPORTANCE_HIGH, channel.importance)
    }
  }

  @Test
  fun namesTheServerFromThePhoneNeverFromTheMessage() {
    configure(label = "Desk")
    receive(message("a", kind = "failed") + ("label" to "From the message"))
    assertEquals(
      "Desk",
      manager.activeNotifications.single().notification.extras.getString(Notification.EXTRA_TEXT)
    )
  }

  @Test
  fun aTestOnlyOpensTheApp() {
    receive(message("a", kind = "test", threadId = null))
    assertEquals(listOf("It works"), titles())
    assertEquals(null, link())
  }

  @Test
  fun dropsWhatItWasNotAskedToShow() {
    receive(message("unknown-server") + ("environmentId" to "other"))
    receive(message("unknown-kind", kind = "other"))
    receive(message("no-thread", threadId = null))
    receive(message("no-time") - "sentAt")
    receive(message("old-approval", age = 251 * MINUTE))
    receive(message("old-outcome", kind = "finished", age = 71 * MINUTE))
    configure(finished = false)
    receive(message("kind-off", kind = "finished"))
    configure(enabled = false)
    receive(message("off"))
    assertTrue(manager.activeNotifications.isEmpty())
  }

  @Test
  fun aNeedsYouMessageStaysValidLongerThanAnOutcome() {
    receive(message("approval", age = 249 * MINUTE))
    receive(message("outcome", kind = "finished", age = 69 * MINUTE))
    // A server whose clock runs ahead still notifies.
    receive(message("ahead", kind = "failed", age = -30 * MINUTE))
    assertEquals(3, manager.activeNotifications.size)
  }

  @Test
  fun showsEachAlertOnceAndForgetsOnlyTheOldest() {
    lifecycle.currentState = Lifecycle.State.RESUMED
    AgentNotifications.setThreadOnScreen("/threads/environment/thread")
    for (id in 0..64) receive(message("alert-$id"))
    lifecycle.currentState = Lifecycle.State.CREATED
    for (id in 1..64) receive(message("alert-$id"))
    assertTrue(manager.activeNotifications.isEmpty())
    receive(message("alert-0"))
    assertEquals("alert-0".hashCode(), manager.activeNotifications.single().id)
  }

  @Test
  fun staysQuietForTheThreadOnScreenHoweverItsIdIsEncoded() {
    lifecycle.currentState = Lifecycle.State.RESUMED
    AgentNotifications.setThreadOnScreen("/threads/environment/provider:thread%201")
    receive(message("shown", threadId = "provider:thread 1"))
    assertTrue(manager.activeNotifications.isEmpty())
    receive(message("other", threadId = "provider:thread 2"))
    assertEquals(1, manager.activeNotifications.size)
    lifecycle.currentState = Lifecycle.State.CREATED
    receive(message("backgrounded", threadId = "provider:thread 1"))
    assertEquals(2, manager.activeNotifications.size)
  }

  @Test
  fun deniedPermissionDoesNotConsumeAnAlert() {
    shadowOf(manager).setNotificationsEnabled(false)
    val message = message("a")
    receive(message)
    assertTrue(manager.activeNotifications.isEmpty())
    shadowOf(manager).setNotificationsEnabled(true)
    receive(message)
    assertEquals(1, manager.activeNotifications.size)
  }
}

/** The ongoing card, which only the showcase capture stages. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [24, 26, 33, 36], manifest = Config.NONE)
class AgentActivityCardTest : AgentNotificationsFixture() {
  private fun card(active: Boolean) = mapOf(
    "active" to active.toString(),
    "activity_title" to "1 active agent",
    "activity_body" to "Test thread · Working",
    "activity_path" to "/threads/environment/thread"
  )

  private fun show(data: Map<String, String>) =
    AgentNotifications.showcase(context, "fcode-dev", data)

  @Test
  fun expandedActivityShowsFiveRowsAndUsesThePriorityThreadRoute() {
    val lines =
      listOf(
        "Approval: First · Project",
        "Input: Second · Project",
        "Failed: Third · Project",
        "Working: Fourth · Project",
        "Done: Fifth · Project"
      )
    show(
      card(true) +
        lines.mapIndexed { index, line -> "activity_line_$index" to line }.toMap()
    )
    val card = manager.activeNotifications.single().notification
    assertEquals(lines.joinToString("\n"), card.extras.getString(Notification.EXTRA_BIG_TEXT))
    assertEquals(
      "fcode-dev://threads/environment/thread",
      shadowOf(card.contentIntent).savedIntent.dataString
    )
  }

  @Test
  fun severalThreadsListEveryRowWithItsStatusAndActionsFollowThePriorityThread() {
    val title = "A long thread title that should wrap rather than disappear"
    val data = card(true) + mapOf(
      "activity_line_0" to "Approval	$title	Project",
      "activity_line_1" to "Working	Another thread	Other project",
      "activity_phase" to "waiting_for_approval",
      "activity_active_count" to "8",
      "activity_attention_count" to "1",
    )
    show(data)
    val card = manager.activeNotifications.single().notification
    assertEquals("1 needs you", card.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
    assertEquals("8 active", card.extras.getString(Notification.EXTRA_SUB_TEXT))
    assertEquals(
      "Approval $title · Project\nWorking Another thread · Other project",
      card.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString()
    )
    assertEquals(
      "Approval $title · Project",
      card.extras.getCharSequence(Notification.EXTRA_TEXT).toString()
    )
    assertEquals(listOf("Approve", "Dismiss"), card.actions.map { it.title.toString() })
    assertEquals(
      "fcode-dev://threads/environment/thread",
      shadowOf(card.actions[0].actionIntent).savedIntent.dataString
    )
    assertEquals("Approve", card.extras.getString(NotificationCompat.EXTRA_SHORT_CRITICAL_TEXT))

    show(
      data + mapOf(
        "activity_phase" to "waiting_for_input",
        "activity_attention_count" to "2",
        "activity_path" to "/threads/another-environment/another-thread",
      )
    )
    val next = manager.activeNotifications.single().notification
    assertEquals("2 need you", next.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
    assertEquals("Answer", next.actions[0].title.toString())
    assertEquals(
      "fcode-dev://threads/another-environment/another-thread",
      shadowOf(next.actions[0].actionIntent).savedIntent.dataString
    )
    assertEquals("Answer", next.extras.getString(NotificationCompat.EXTRA_SHORT_CRITICAL_TEXT))
  }

  @Test
  fun waitingCardsIgnoreMutableThreadTimestampsEvenAfterRename() {
    val now = System.currentTimeMillis()
    for (phase in listOf("waiting_for_approval", "waiting_for_input")) {
      val status = if (phase == "waiting_for_approval") "Approval" else "Input"
      for ((title, updatedAt) in listOf("Original" to now - 1200000L, "Renamed" to now)) {
        show(
          card(true) + mapOf(
            "activity_line_0" to "$status\t$title\tProject",
            "activity_phase" to phase,
            "activity_since" to updatedAt.toString()
          )
        )
        val card = manager.activeNotifications.single().notification
        assertEquals(title, card.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
        assertFalse(card.extras.getBoolean(Notification.EXTRA_SHOW_WHEN))
        assertFalse(card.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
      }
    }
  }

  @Test
  fun aSingleThreadUsesItsTitleAndNeverShowsAProgressBar() {
    val data = card(true) + mapOf(
      "activity_line_0" to "Working	Update dashboard	Project",
      "activity_phase" to "running",
    )
    show(data)
    val working = manager.activeNotifications.single().notification
    assertEquals(
      "Update dashboard",
      working.extras.getCharSequence(Notification.EXTRA_TITLE).toString()
    )
    assertEquals(
      "Working Project",
      working.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString()
    )
    assertEquals(null, working.extras.getString(Notification.EXTRA_SUB_TEXT))
    assertEquals("Working", working.extras.getString(NotificationCompat.EXTRA_SHORT_CRITICAL_TEXT))
    assertFalse(working.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
    for (phase in listOf(
      "waiting_for_approval",
      "waiting_for_input",
      "stale",
      "failed",
      "completed"
    )) {
      val active = phase != "failed" && phase != "completed"
      show(
        data + mapOf(
          "activity_phase" to phase,
          "active" to active.toString(),
          "activity_expires_at" to (System.currentTimeMillis() + 900000).toString(),
        )
      )
      val card = manager.activeNotifications.single().notification
      assertEquals(
        "android.app.Notification\$BigTextStyle",
        card.extras.getString(Notification.EXTRA_TEMPLATE)
      )
      assertEquals(
        active || Build.VERSION.SDK_INT >= 36,
        NotificationCompat.isRequestPromotedOngoing(card)
      )
      if (!active) {
        assertEquals(
          if (Build.VERSION.SDK_INT < 36) {
            null
          } else if (phase == "failed") {
            "Failed"
          } else {
            "Done"
          },
          card.extras.getString(NotificationCompat.EXTRA_SHORT_CRITICAL_TEXT)
        )
        assertEquals(if (Build.VERSION.SDK_INT >= 36) 1 else 0, card.actions?.size ?: 0)
      }
    }
  }

  @Test
  fun olderRowsStillSelectTheNativeStateAndAction() {
    show(
      card(true) + mapOf(
        "activity_line_0" to "Input	Choose an icon	Project",
      )
    )
    val card = manager.activeNotifications.single().notification
    assertEquals("Choose an icon", card.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
    assertEquals("Answer", card.actions.first().title.toString())
    assertEquals(2, card.actions.size)
    assertFalse(card.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
  }

  @Test
  fun multipleAgentsUseTheChipCountAndFinishedThreadsRemainInTheSummary() {
    val data = card(true) + mapOf(
      "activity_line_0" to "Working	Build feature	Project",
      "activity_line_1" to "Done	Write tests	Project",
      "activity_phase" to "running",
      "activity_active_count" to "2",
    )
    show(data)
    val card = manager.activeNotifications.single().notification
    assertEquals("2 live", card.extras.getString(NotificationCompat.EXTRA_SHORT_CRITICAL_TEXT))
    assertEquals("2 working", card.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
    assertEquals("Project · 2 active", card.extras.getString(Notification.EXTRA_SUB_TEXT))
    assertEquals(
      "Working Build feature\nDone Write tests",
      card.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString()
    )
    show(data + ("activity_active_count" to "15"))
    assertEquals(
      "9+ live",
      manager.activeNotifications.single().notification.extras
        .getString(NotificationCompat.EXTRA_SHORT_CRITICAL_TEXT)
    )
    show(
      data + mapOf(
        "activity_line_0" to "Failed	Build feature	Project",
        "activity_phase" to "failed",
        "activity_active_count" to "0",
        "active" to "false",
        "activity_expires_at" to (System.currentTimeMillis() + 900000).toString(),
      )
    )
    val finished = manager.activeNotifications.single().notification
    assertEquals(
      "Finished, 1 failed",
      finished.extras.getCharSequence(Notification.EXTRA_TITLE).toString()
    )
    assertEquals("Project · 2 threads", finished.extras.getString(Notification.EXTRA_SUB_TEXT))
  }

  @Test
  fun blankTitleCannotMakeAnActivityIneligibleForPromotion() {
    show(card(true) + ("activity_title" to "  "))
    assertEquals(
      "Agent activity",
      manager.activeNotifications.single().notification.extras.getString(Notification.EXTRA_TITLE)
    )
  }

  @Test
  fun stagedAlertAndCardUseVersionAppropriatePriorityAndPromotion() {
    show(card(true) + mapOf("alert_id" to "a", "alert_title" to "Test thread"))
    val alert = manager.activeNotifications.single { it.tag.startsWith("t3-agent-alert/") }.notification
    val card = manager.activeNotifications.single { it.tag == "t3-agent-activity" }.notification
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
      assertEquals(Notification.PRIORITY_HIGH, alert.priority)
      assertEquals(Notification.PRIORITY_LOW, card.priority)
      assertEquals(0, card.defaults)
    } else {
      assertEquals(
        NotificationManager.IMPORTANCE_LOW,
        manager.getNotificationChannel(card.channelId).importance
      )
    }
    assertTrue(NotificationCompat.isRequestPromotedOngoing(card))
    assertFalse(NotificationCompat.isRequestPromotedOngoing(alert))
    assertEquals(Notification.VISIBILITY_PRIVATE, card.visibility)
  }

  @Test
  @Config(sdk = [24, 25])
  fun legacyExpiryRemovesTheCardAndDismissalCancelsIt() {
    val alarms = shadowOf(context.getSystemService(AlarmManager::class.java))
    show(card(true))
    AgentNotifications.expire(context, System.currentTimeMillis() + 3 * 60 * MINUTE)
    assertTrue(manager.activeNotifications.isEmpty())
    show(card(true))
    assertEquals(1, alarms.scheduledAlarms.size)
    AgentNotifications.dismiss(context)
    assertTrue(alarms.scheduledAlarms.isEmpty())
    assertTrue(manager.activeNotifications.isEmpty())
  }
}
