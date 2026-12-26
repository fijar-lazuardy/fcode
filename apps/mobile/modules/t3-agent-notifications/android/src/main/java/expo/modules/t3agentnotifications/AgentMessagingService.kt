package expo.modules.t3agentnotifications

import com.google.firebase.messaging.RemoteMessage
import expo.modules.notifications.service.ExpoFirebaseMessagingService

/** Messages are data-only and posted here; token changes still reach expo-notifications. */
class AgentMessagingService : ExpoFirebaseMessagingService() {
  override fun onMessageReceived(remoteMessage: RemoteMessage) {
    AgentNotifications.receive(this, remoteMessage.data)
  }
}
