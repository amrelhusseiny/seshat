# Single sign-on

Seshat is a single-user notebook. SSO is optional, and it can only sign in the
**owner account** once that account has a linked identity. It never provisions a
second account: a provider identity that is not linked is refused with
`PermissionDenied` ("this is a single-user deployment").

The **Settings → Single sign-on** screen was removed with the multi-user
interface. Identity providers are now configured outside the app, through the
declarative configuration files or the `IdentityProviderService` API.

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

## Configure a provider

Declare the provider and the owner's link in the configuration directory, then
restart the server (or run `memos config apply`). This example keeps the owner's
existing password sign-in and links one provider identity:

```json
{
  "identityProviders": [
    {
      "name": "identity-providers/company-sso",
      "type": "OAUTH2",
      "title": "Company SSO",
      "config": {
        "oauth2Config": {
          "clientId": "seshat",
          "clientSecret": "${env:OIDC_CLIENT_SECRET}",
          "authUrl": "https://idp.example.com/oauth/authorize",
          "tokenUrl": "https://idp.example.com/oauth/token",
          "userInfoUrl": "https://idp.example.com/oauth/userinfo",
          "scopes": ["openid", "profile", "email"],
          "fieldMapping": { "identifier": "sub", "displayName": "name", "email": "email" }
        }
      }
    }
  ],
  "users": [
    {
      "name": "users/owner",
      "username": "owner",
      "role": "ADMIN",
      "password": "${file:/run/secrets/owner-password}"
    }
  ],
  "linkedIdentities": [
    {
      "name": "users/owner/linkedIdentities/company-sso",
      "externalUid": "${env:OWNER_SSO_SUBJECT}"
    }
  ]
}
```

Declare exactly one user. `externalUid` must match the provider's identifier
claim; the link is what lets the provider sign that account in.

The provider fields are:

| Field | Meaning |
| --- | --- |
| Authorization URL | The provider's OAuth2 authorize endpoint |
| Token URL | The endpoint that exchanges the code for an access token |
| User info URL | The endpoint that returns the signed-in user's claims |
| Scopes | OAuth2 scopes separated by spaces, for example `openid profile email` |
| Identifier claim | The claim that uniquely identifies the user; sign-in fails when it is empty |
| Display name claim | Optional; falls back to the identifier |
| Email claim | Optional |
| Avatar URL claim | Optional |

An optional **identifier filter** is a regular expression the mapped identifier
must match. An empty filter allows every identifier. Use it to restrict sign-in
to one organization, for example `^owner@example\.com$`.

The client secret is write-only. It is never returned by the API after saving;
leave it blank while editing to keep the stored value.

## Accounts

- A linked identity signs in to the owner account.
- An unlinked identity is refused. The miss path does not create a user, even
  when registration or password auth is enabled.
- The owner can link or unlink an identity through
  `users/{username}/linkedIdentities`; see the [API guide](../api.md).
- An email claim never takes over an account. It is used only as a profile
  field when it is well formed.
- If `disallowPasswordAuth` is set in the general instance settings, make sure
  the owner identity is linked **before** you restart with that setting,
  otherwise there is no way to sign in.

## API

Providers and links are available under the authenticated API:

```http
GET    /api/identity-providers
POST   /api/identity-providers
PATCH  /api/identity-providers/{id}
DELETE /api/identity-providers/{id}

GET    /api/users/{user}/linkedIdentities
POST   /api/users/{user}/linkedIdentities
DELETE /api/users/{user}/linkedIdentities/{id}
```

See the [API guide](../api.md) for authentication and error handling, and
[Declarative configuration](../design/declarative-configuration.md) for the file
format.
