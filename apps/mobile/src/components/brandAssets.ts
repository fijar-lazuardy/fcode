import Constants from "expo-constants";

const appVariant = Constants.expoConfig?.extra?.appVariant;

export const FCODE_BRAND_MARK_SOURCE =
  appVariant === "development"
    ? require("../../assets/icon-dev.png")
    : appVariant === "preview"
      ? require("../../assets/icon-preview.png")
      : require("../../assets/icon-prod.png");
