# Single sign-on

Seshat signs users in through an OAuth2 identity provider (GitHub, GitLab,
Google or any compatible provider). Only an administrator can add or change a
provider: **Settings → Single sign-on**.

## Callback URL

Register this callback with the provider:

```
{instanceURL}/auth/callback
```

`instanceURL` is the canonical public origin, including scheme and port. Set
`MEMOS_INSTANCE_URL` on the server (for example
`https://notes.example.com`) so the callback is built correctly. Sign-in is
rejected when the callback origin does not match the instance URL, including a
different scheme or port.

## Add a provider

1. Create an OAuth application at the provider.
2. Set its redirect URI to `{instanceURL}/auth/callback`.
3. In Seshat, open **Settings → Single sign-on → Create** and pick a template,
   or choose **Custom OAuth2**.
4. Fill in the client ID, client secret and endpoints:

| Field | Meaning |
| --- | --- |
| Authorization URL | The provider's OAuth2 authorize endpoint |
| Token URL | The endpoint that exchanges the code for an access token |
| User info URL | The endpoint that returns the signed-in user's claims |
| Scopes | Space-separated scopes, for example `openid profile email` |
| Identifier claim | The claim that uniquely identifies the user; sign-in fails when it is empty |
| Display name claim | Optional; falls back to the identifier |
| Email claim | Optional |
| Avatar URL claim | Optional |

5. Optionally set an **identifier filter**: a regular expression the mapped
   identifier must match. An empty filter allows every identifier. Use it to
   restrict sign-in to one organization, for example `^alice@example\.com$`.
6. Save and sign out to test the provider's button on the sign-in page.

The client secret is write-only. It is never returned by the API after saving;
leave the field blank while editing to keep the stored value.

## Accounts

- A known identity signs in to its linked account.
- A signed-in user can link a provider identity to the current account.
- A new identity creates an account only when registration is allowed. Disable
  registration in instance settings to make SSO an invite-only door for
  existing accounts.
- An email claim never takes over an account that already holds that address.
  If the address is malformed or already used, the new account is created
  without an email.
- A provider identity is bound to one account. Signing in while a different
  account is active fails instead of merging the two.

## Declarative configuration

Providers can also be declared in the configuration directory, where they are
managed outside the interface and shown as managed. See
[Declarative configuration](../design/declarative-configuration.md).

The API is under `identity-providers`:

```http
GET    /api/identity-providers
POST   /api/identity-providers
PATCH  /api/identity-providers/{id}
DELETE /api/identity-providers/{id}
```

See the [API guide](../api.md) for authentication and error handling.
