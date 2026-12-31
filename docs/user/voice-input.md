# Voice input

On the phone you can dictate a message instead of typing it. Tap the microphone in the message box, speak,
then confirm. The text lands in your message, where you can change it before you send. A recording can last
five minutes. The desktop app has no voice input.

## Choose where audio goes

By default audio stays on the phone. This needs Android 12 or later with Google's speech services, or an
iPhone with iOS 26 or later. The first time, the phone may download a speech model.

To use something else, open **Settings → Voice → Transcribe on**:

- **One of your servers.** The phone sends the finished recording there, and the server turns it into text
  with a model that runs on it. Choose **Local model** to download one. This also works on phones without
  speech recognition of their own.
- **A cloud provider.** Under **Cloud providers**, pick OpenAI, Grok or OpenRouter and enter an API key.
  The recording goes to your server and from there to the provider, which bills your account. The key is
  saved on the server, and everyone who may dictate on that server can use it.

Choose **This device** to stop sharing recordings.

If the server you chose is offline, dictation waits for it. Lokal never sends a recording somewhere else.

## Choose a microphone

**Settings → Voice** lists your microphones in order of preference, and Lokal uses the first one that is
connected. Drag to change the order. Android may still pick another microphone if it can't use the one you
prefer.
