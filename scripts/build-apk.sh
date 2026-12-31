#!/usr/bin/env bash
# Builds an installable Android APK on this machine and puts it in release/.
#
#   scripts/build-apk.sh [production|preview] [--abi <abi>] [--install]
#
#   production   "Lokal" (default)
#   preview      "Lokal Preview", which installs beside it
#   --abi        arm64-v8a (default, almost every phone), armeabi-v7a, or x86_64 (emulator)
#   --install    install on the connected phone or emulator afterwards
#
# Needs the Android SDK (ANDROID_HOME, default ~/Android/Sdk) and JDK 17.
set -euo pipefail

die() {
  echo "build-apk: $*" >&2
  exit 1
}

variant=production
abi=arm64-v8a
install=false
while [ $# -gt 0 ]; do
  case "$1" in
    production | preview) variant="$1" ;;
    --abi)
      abi="${2-}"
      shift
      ;;
    --install) install=true ;;
    -h | --help)
      sed -n '2,/^set /{/^set /d;s/^# \{0,1\}//;p;}' "$0"
      exit 0
      ;;
    *) die "unknown argument: $1 (see --help)" ;;
  esac
  shift || die "--abi needs a value"
done
case "$abi" in
  arm64-v8a | armeabi-v7a | x86_64) ;;
  *) die "unknown abi: '$abi'" ;;
esac

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
mobile="$repo/apps/mobile"

export ANDROID_HOME="${ANDROID_HOME:-$HOME/Android/Sdk}"
[ -d "$ANDROID_HOME/platforms" ] || die "no Android SDK in $ANDROID_HOME; set ANDROID_HOME"
# Gradle refuses to build when the deprecated variable names another SDK.
export ANDROID_SDK_ROOT="$ANDROID_HOME"
if [ -z "${JAVA_HOME:-}" ] && [ -d /usr/lib/jvm/java-17-openjdk ]; then
  export JAVA_HOME=/usr/lib/jvm/java-17-openjdk
fi
[ -d "$repo/node_modules" ] || die "dependencies are missing; run 'vp i' first"

adb="$ANDROID_HOME/platform-tools/adb"
if $install; then
  # Fail before the long build, not after it.
  "$adb" get-state >/dev/null || die "--install needs exactly one connected device (or set ANDROID_SERIAL)"
fi

mkdir -p "$repo/release"
# Two builds share the generated android/ folder, and the second would delete it under the first.
if command -v flock >/dev/null; then
  exec 9>"$repo/release/.build-apk.lock"
  flock -n 9 || die "another APK build is running in this checkout; wait for it to finish"
fi

export APP_VARIANT="$variant" NODE_ENV=production EXPO_NO_GIT_STATUS=1

# android/ is generated and ignored by git. A clean one keeps the ids and icons of another
# variant out of this build.
cd "$mobile"
vp exec expo prebuild --clean --platform android --no-install

# app.config.ts hands the file to the build only when it lists this variant's package.
if [ -f android/app/google-services.json ]; then
  echo "build-apk: notifications included"
else
  echo "build-apk: notifications not included, no google-services.json for $variant (see docs/user/mobile-notifications.md)"
fi

cd "$mobile/android"
./gradlew :app:assembleRelease "-PreactNativeArchitectures=$abi" \
  -x lintVitalAnalyzeRelease -x lintVitalRelease 9>&-

apk="$repo/release/lokal-$variant-$abi-$(git -C "$repo" rev-parse --short HEAD).apk"
cp app/build/outputs/apk/release/app-release.apk "$apk"
echo "Built $apk ($(du -h "$apk" | cut -f1))"

if $install; then
  "$adb" install -r "$apk"
fi
