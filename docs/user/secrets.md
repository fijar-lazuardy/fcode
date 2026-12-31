# Secrets

## When an agent asks for a secret

An agent that needs a token or password shows a card in the thread instead of asking you to paste it into
the chat. Enter the value and choose **Save securely**, or choose **Decline**.

The value never appears in the conversation. Most requests keep it from the agent too: Lokal gives it to
the tool that needs it. When the agent has to run a command with it, the card says so, and the value goes
into a private file that the agent's commands can read for about 24 hours.

## Keys you enter in settings

API keys, tokens and secret variables you save for a provider or MCP server stay on the server and are
never shown again. To change one, enter a new value.

Agents run as the same user as the server and can read what that user can read. Give Lokal keys that can
do no more than needed.
