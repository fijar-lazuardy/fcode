# Mobile notifications

The Android app can tell you when an agent needs approval or has a question, and when a thread
finishes or fails, also while the app is closed. A thread you stop yourself stays quiet, and a
subagent only notifies you when it needs you. iPhone has no notifications yet.

Your own server sends them through [Firebase Cloud Messaging](https://firebase.google.com/docs/cloud-messaging),
using a Firebase project that you own. Setting it up takes four steps and is done once.

## 1. Create a Firebase project

1. In the [Firebase console](https://console.firebase.google.com), add a project. Turn Google
   Analytics off; nothing here uses it.
2. Add an Android app with the package name `dev.lazu.lokal.mobile` (`dev.lazu.lokal.mobile.preview` for
   the preview app).
3. Download its `google-services.json`.

## 2. Build the app with it

Put the file at `apps/mobile/google-services.json` in your checkout, or keep it elsewhere and set
`T3CODE_ANDROID_GOOGLE_SERVICES_FILE` to its absolute path in `.env.local` at the repository root.
Then build and install:

```bash
scripts/build-apk.sh --install
```

The script says whether notifications are included. Git ignores the file.

## 3. Give your server a key

1. In the Firebase console, open **Project settings**, then **Service accounts**, and generate a
   new private key.
2. On the machine that runs your server:

```bash
lokal notifications set-key ~/Downloads/your-project-firebase-adminsdk.json
```

The server keeps its own copy, so you can delete the download. The key lets its holder send
notifications through your project: keep it off shared machines and out of repositories. Repeat
this on each server that should notify you. `lokal notifications status` shows what is set, and
`lokal notifications clear-key` removes it.

## 4. Turn them on

On the phone, open **Settings**, then **Notifications**, and switch them on. Android asks for
permission. You can switch off **Needs you**, **Finished** or **Failed** one by one. Each server
shows **Ready**, or what is missing, and **Send test** checks the whole path.

Switching notifications off, removing a server or revoking the phone on the server stops them.

## What a notification shows

It names the thread, what happened and the project, and the server if you have paired more than
one. Expand it to read the command or change an agent wants to run, or its question. Very long text
is shortened in the middle and says so, and your phone may show only the first lines: open the
thread to read all of it. On a locked screen, your Android settings can hide these details and show
only a general message.

Without the details, for example from an older server, you get the general message alone. Update
the server, then open the app once.

## Answer from the notification

Many approval requests come with **Allow once** and **Decline**. They answer that one request, and
the agent carries on. To allow something for a whole session, to answer a question, or to reply,
open the thread.

- Your phone asks you to unlock it first. Before Android 12 the buttons only appear if your phone
  has no secure lock.
- Your phone has to reach your server, so keep Tailscale on if that is how you connect. If it
  can't, the notification says so and you can try again.
- A request that was already answered, has expired or has changed is left alone, and the
  notification tells you.
- Requests that need a closer look have no buttons.

## What Google sees

Each message carries the kind of notification, a scrambled id of the alert, the ids of the server
and thread, and the time. The thread title, project name, command, question and the permission to
answer are sealed with a key that your phone made and gave only to your own server, so Google
cannot read them. Google also sees that your server sends to your phone, when, and roughly how much.

On the phone itself, an app that you allow to read notifications can read what yours show.

## If they arrive late

Some phones hold back background apps to save battery. On Samsung phones, open **Settings**, then
**Apps**, **Lokal**, **Battery**, and choose **Unrestricted**. Also check that Lokal is not listed
under **Sleeping apps** in the battery settings. Force stopping an app blocks its notifications
until you open it again.
