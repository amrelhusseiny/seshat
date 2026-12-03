# Webhooks

A webhook sends memo activity to a URL you own. Each account manages its own
webhooks in **Settings → Webhooks**; only that account's memos trigger them.

## Create a webhook

1. Open **Settings → Webhooks** and choose **Create**.
2. Give it a name and an `https://` URL that can accept a JSON `POST`.
3. Save. Seshat generates a Standard Webhooks signing secret (`whsec_…`) and
   shows it once. Copy it into the receiver's configuration.

The URL is validated before saving. Links to loopback, private, reserved and
link-local addresses are rejected when the webhook is created and again when it
is delivered, so a webhook cannot be used to reach the server's own network.
Use a public endpoint, or a tunnel that exposes one.

You can reveal the signing secret later in the edit dialog if you lose it. A
webhook with no secret is allowed, but unsigned deliveries cannot be verified.

## Events

| `activityType` | Sent when |
| --- | --- |
| `memos.memo.created` | The account creates a memo |
| `memos.memo.updated` | The account updates a memo |
| `memos.memo.deleted` | The account deletes a memo |
| `memos.memo.comment.created` | Someone comments on the account's memo |

Comment events go to the author of the memo being commented on, not to the
comment author.

## Request

Seshat sends `POST` with `content-type: application/json` and a body shaped like
this:

```json
{
  "url": "https://example.com/hooks/seshat",
  "activityType": "memos.memo.created",
  "creator": "users/demo",
  "memo": {
    "name": "memos/abc123",
    "content": "Sprint planning notes",
    "visibility": "PRIVATE",
    "createTime": "2026-12-03T09:00:00Z"
  }
}
```

`memo` uses the same JSON shape as the API's `Memo` message, including tags,
attachments and relations that the event's owner can read. A deleted memo is
sent from a pre-delete snapshot.

## Signing

When a signing secret is set, every request carries the Standard Webhooks
headers:

| Header | Value |
| --- | --- |
| `webhook-id` | A unique message id, `msg_…` |
| `webhook-timestamp` | Unix seconds |
| `webhook-signature` | `v1,<base64 HMAC-SHA256>` |

The signed content is:

```
{webhook-id}.{webhook-timestamp}.{raw request body}
```

The key is the secret after `whsec_`, base64-decoded. A Node receiver can verify
it like this:

```js
import { createHmac, timingSafeEqual } from "node:crypto";

const key = Buffer.from(secret.slice("whsec_".length), "base64");
const signed = `${req.headers["webhook-id"]}.${req.headers["webhook-timestamp"]}.${rawBody}`;
const expected = createHmac("sha256", key).update(signed).digest("base64");
const received = req.headers["webhook-signature"].replace(/^v1,/, "");

if (!timingSafeEqual(Buffer.from(expected), Buffer.from(received))) {
  return res.status(401).end();
}
```

Reject old timestamps as well; a signature stays valid for the body and time it
was produced.

## Delivery

- A delivery succeeds on any `2xx` response. The body is ignored.
- The timeout is 30 seconds.
- Delivery is asynchronous and best effort: there are no automatic retries, and
  a delivery is dropped when the bounded queue is full. Log the `webhook-id` in
  the receiver if you need to reconcile.
- Failures are logged on the server with the destination URL and event type; the
  signing secret and payload are not logged.

## Managing webhooks with the API

```http
GET    /api/users/{user}/webhooks
POST   /api/users/{user}/webhooks
PATCH  /api/users/{user}/webhooks/{id}
DELETE /api/users/{user}/webhooks/{id}
GET    /api/users/{user}/webhooks/{id}:getSigningSecret
```

The signing secret is write-only in the normal representation; the
`:getSigningSecret` method returns it to the owner. See the [API guide](../api.md).
