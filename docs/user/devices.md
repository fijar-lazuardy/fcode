# Devices

Agents can test mobile work on an Android emulator or iOS simulator that runs on the server, and you can
watch and control it from your phone.

## Turn it on

This feature has no switch in the apps yet. On the server, add these lines to
`~/.lokal/userdata/settings.json`, keeping what is already there:

```json
{
  "enableDeviceSupport": true,
  "enableAgentDeviceAccess": true
}
```

The second one lets agents use devices. Start a new thread afterwards, so its agent gets the device tools.

Android needs the SDK Platform-Tools, Emulator and Command-line Tools on the server, and a virtual device
made in Android Studio. If the SDK is in an unusual place,
[set](./install.md#set-environment-variables) `ANDROID_HOME`. Live video of an emulator also needs `ffmpeg`
with the libx264 encoder. iOS needs a server on macOS with Xcode, which Lokal doesn't support.

## Watch a device

Ask the agent to open the app on an emulator and test it. When it does, open the thread on your phone and
tap the device button above the message box. You can tap and type on the live screen. Closing the view
leaves the device running for the agent.

Lokal provides the screen and the controls. Building and installing your app, and running servers such as
Metro, is up to the agent or you.
