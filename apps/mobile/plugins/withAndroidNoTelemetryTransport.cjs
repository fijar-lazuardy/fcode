const { withAndroidManifest, AndroidConfig } = require("expo/config-plugins");

// expo-camera's QR scanner is Google ML Kit, which reports usage metrics to Google through the
// datatransport library. Without its backend the metrics are dropped before anything is stored or
// scheduled, so the scheduler that would upload them goes too. Scanning runs on the device.
const REMOVED = {
  service: [
    "com.google.android.datatransport.runtime.backends.TransportBackendDiscovery",
    "com.google.android.datatransport.runtime.scheduling.jobscheduling.JobInfoSchedulerService",
  ],
  receiver: [
    "com.google.android.datatransport.runtime.scheduling.jobscheduling.AlarmManagerSchedulerBroadcastReceiver",
  ],
};

module.exports = function withAndroidNoTelemetryTransport(config) {
  return withAndroidManifest(config, (nextConfig) => {
    AndroidConfig.Manifest.ensureToolsAvailable(nextConfig.modResults);
    const application = AndroidConfig.Manifest.getMainApplicationOrThrow(nextConfig.modResults);
    for (const [tag, names] of Object.entries(REMOVED)) {
      application[tag] = [
        ...(application[tag] ?? []).filter((entry) => !names.includes(entry.$["android:name"])),
        ...names.map((name) => ({ $: { "android:name": name, "tools:node": "remove" } })),
      ];
    }
    return nextConfig;
  });
};
