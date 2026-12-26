package expo.modules.t3agentnotifications

import android.content.ActivityNotFoundException
import android.content.Intent
import android.os.Build
import android.provider.Settings
import com.google.firebase.FirebaseApp
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition

class T3AgentNotificationsModule : Module() {
  override fun definition() = ModuleDefinition {
    Name("T3AgentNotifications")

    Function("isFirebaseAvailable") {
      appContext.reactContext?.let { FirebaseApp.getApps(it).isNotEmpty() } ?: false
    }

    Function("configurePhoneNotifications") { config: String ->
      appContext.reactContext?.let { AgentNotifications.configure(it, config) }
    }

    // Returned for registration only; JavaScript does not keep it.
    Function("phoneNotificationKey") { environmentId: String ->
      appContext.reactContext?.let { PhoneNotificationKeys.keyFor(it, environmentId) }
    }

    Function("keepPhoneNotificationKeys") { environmentIds: List<String> ->
      appContext.reactContext?.let { PhoneNotificationKeys.keepOnly(it, environmentIds) }
    }

    Function("showShowcaseActivity") { scheme: String, data: Map<String, String> ->
      appContext.reactContext?.let { AgentNotifications.showcase(it, scheme, data) }
    }

    Function("setThreadOnScreen") { path: String? ->
      AgentNotifications.setThreadOnScreen(path)
    }

    Function("openLiveUpdateSettings") {
      val context = appContext.reactContext
      if (context == null || Build.VERSION.SDK_INT < 36) {
        false
      } else {
        try {
          context.startActivity(
            Intent(Settings.ACTION_APP_NOTIFICATION_PROMOTION_SETTINGS)
              .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
              .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
          )
          true
        } catch (_: ActivityNotFoundException) {
          false
        }
      }
    }
  }
}
