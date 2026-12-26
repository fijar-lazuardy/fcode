import * as Notifications from "expo-notifications";
import { Platform } from "react-native";

import { showAndroidShowcaseAgentActivity } from "../agent-awareness/androidNotifications";
import { showcaseAndroidActivityData, type AgentActivityProps } from "./showcaseAgentActivity";

/** Android only: the scene shows the app's own notifications. */
export async function stageShowcaseAgentActivity(
  activity: AgentActivityProps,
  now: number,
): Promise<true | string> {
  if (Platform.OS !== "android") return `unsupported platform ${Platform.OS}`;
  const permission = await Notifications.requestPermissionsAsync();
  if (!permission.granted) return `notification permission ${permission.status}`;
  await Notifications.dismissAllNotificationsAsync();
  return (
    showAndroidShowcaseAgentActivity(showcaseAndroidActivityData(activity, now)) ||
    "native showShowcaseActivity missing"
  );
}
