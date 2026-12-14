# Signing Key

Console sessions are JWTs signed with HMAC-SHA256. The signing key stays on the server; the console only ever shows its fingerprint.

## What the console shows

**Settings → Signing Key** displays:

- The signing algorithm (HS256)
- Key fingerprint: the first 16 hex characters of the key's SHA-256
- Key length
- Key source
- Credential lifetime and cookie lifetime
- Whether rotation is currently allowed

The fingerprint exists for multi-replica verification: two instances that report the same fingerprint share the same key. If they differ, a session created on one replica will not be accepted by the other.

## Key sources

| Source         | Meaning                                                        |
| -------------- | -------------------------------------------------------------- |
| Database       | Stored in the database, managed from the console, rotatable    |
| Environment    | Injected through `JWT_SECRET`, not editable from the console   |
| Generated      | Created on first start and persisted                           |
| Default        | Built-in development fallback; do not use in production        |

## Rotation

Rotating generates a new random key, persists it and activates it immediately.

- You must type `ROTATE` to confirm.
- **Every session signed with the old key stops working right away, including the current one.** Users sign in again.
- If the key comes from the `JWT_SECRET` environment variable, the API rejects the request with 409. Editing it in the console would be overwritten by the environment on the next settings read; change the variable and restart instead.

## API

| Method | Path                              | Description                          |
| ------ | --------------------------------- | ------------------------------------ |
| GET    | `/api/v1/admin/auth-token/`       | Read key status (never the key)      |
| POST   | `/api/v1/admin/auth-token/rotate` | Rotate; body `{"confirm":"ROTATE"}`  |

Both require the admin role.