import Constants from "expo-constants";
import { requireOptionalNativeModule } from "expo";
import { Linking, Platform } from "react-native";

interface AndroidAgentNotifications {
  isFirebaseAvailable?(): boolean;
  configurePhoneNotifications?(config: string): void;
  setThreadOnScreen?(path: string | null): void;
  phoneNotificationKey?(environmentId: string): string | null;
  keepPhoneNotificationKeys?(environmentIds: ReadonlyArray<string>): void;
  openLiveUpdateSettings?(): boolean;
  showShowcaseActivity?(scheme: string, data: Record<string, string>): void;
}

const native =
  Platform.OS === "android"
    ? requireOptionalNativeModule<AndroidAgentNotifications>("T3AgentNotifications")
    : null;

export function appScheme(): string {
  const scheme = Constants.expoConfig?.scheme;
  return (Array.isArray(scheme) ? scheme[0] : scheme) ?? "fcode";
}

/** Whether the app was built with a Firebase file, without which nothing can arrive. */
export function isAndroidFirebaseAvailable(): boolean {
  return native?.isFirebaseAvailable?.() ?? false;
}

/** Saved natively, so a message is handled with the app's JavaScript not running. */
export function configureAndroidPhoneNotifications(config: string): void {
  native?.configurePhoneNotifications?.(config);
}

/** The key this server seals alert text with, made on first use. Null when there is none. */
export function androidPhoneNotificationKey(environmentId: string): string | null {
  try {
    return native?.phoneNotificationKey?.(environmentId) ?? null;
  } catch {
    // Without a key the server still notifies, with no thread text.
    return null;
  }
}

export function keepAndroidPhoneNotificationKeys(environmentIds: ReadonlyArray<string>): void {
  native?.keepPhoneNotificationKeys?.(environmentIds);
}

export function showAndroidShowcaseAgentActivity(data: Record<string, string>): boolean {
  if (!native?.showShowcaseActivity) return false;
  native.showShowcaseActivity(appScheme(), data);
  return true;
}

export function setAndroidThreadOnScreen(path: string | null): void {
  native?.setThreadOnScreen?.(path);
}

/** @public */
export function supportsAndroidLiveUpdateSettings(): boolean {
  return Platform.OS === "android" && Number(Platform.Version) >= 36;
}

/** @public */
export async function openAndroidLiveUpdateSettings(): Promise<void> {
  if (!native?.openLiveUpdateSettings?.()) {
    await Linking.openSettings();
  }
}
