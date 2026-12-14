# Local License

KubeOsprey reads a local license file that declares the licensee, an expiry date and an optional feature list. **Validation is entirely local**: no online activation, no telemetry, and no signature chain — the file content itself is the declaration.

Without a license file the instance runs as the community edition.

## File format

Paste raw JSON, or Base64-encoded JSON when you need a single line.

```json
{
  "licensee": "Fadewalk",
  "issuedAt": "2026-12-01T00:00:00Z",
  "expiresAt": "2027-12-01T00:00:00Z",
  "maxNodes": 100,
  "features": ["node-pools", "license-console"]
}
```

| Field       | Required | Description                          |
| ----------- | -------- | ------------------------------------ |
| `licensee`  | Yes      | Licensed entity                      |
| `expiresAt` | Yes      | Expiry, RFC3339                      |
| `issuedAt`  | No       | Issue time, RFC3339                  |
| `maxNodes`  | No       | Node ceiling; must not be negative   |
| `features`  | No       | Feature identifiers                  |

## Status

| Status      | Condition                     |
| ----------- | ----------------------------- |
| Community   | No license file imported      |
| Active      | More than 30 days to expiry   |
| Expiring    | 30 days or fewer to expiry    |
| Expired     | Past the expiry date          |

The console shows the remaining days and a fingerprint of the file (first 16 hex characters of its SHA-256), which is how you confirm that two environments imported the same license.

## In the console

Go to **Settings → Local License** to import a license or delete the current one and fall back to the community edition. Importing replaces the previous license.

## API

| Method | Path                     | Description                     |
| ------ | ------------------------ | ------------------------------- |
| GET    | `/api/v1/admin/license/` | Read the current license        |
| PUT    | `/api/v1/admin/license/` | Import or replace a license     |
| DELETE | `/api/v1/admin/license/` | Delete it and revert to community |

All three require the admin role.