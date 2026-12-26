const { withAndroidManifest, AndroidConfig } = require("expo/config-plugins");

const EXPO_MESSAGING_SERVICE = "expo.modules.notifications.service.ExpoFirebaseMessagingService";
const AUTO_INIT = "firebase_messaging_auto_init_enabled";

// Both belong to the app's own manifest: a library cannot remove another library's service, which
// t3-agent-notifications replaces with one of its own.
module.exports = function withAndroidPhoneNotifications(config) {
  return withAndroidManifest(config, (nextConfig) => {
    AndroidConfig.Manifest.ensureToolsAvailable(nextConfig.modResults);
    const application = AndroidConfig.Manifest.getMainApplicationOrThrow(nextConfig.modResults);
    application.service = [
      ...(application.service ?? []).filter(
        (entry) => entry.$["android:name"] !== EXPO_MESSAGING_SERVICE,
      ),
      { $: { "android:name": EXPO_MESSAGING_SERVICE, "tools:node": "remove" } },
    ];
    // Without this Firebase makes a token at first launch, before the user has asked for any.
    AndroidConfig.Manifest.addMetaDataItemToMainApplication(application, AUTO_INIT, "false");
    return nextConfig;
  });
};
