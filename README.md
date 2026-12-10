# Coffee Bud Backend

Server implementation for <a href="https://coffeebud-client.fly.dev" target="_blank">Coffee Bud</a> - a companion web app for a tamagotchi-style habit tracker device. The web client implementation is in [this repo](https://github.com/linhhvo/coffeebud-frontend). To test the deployed app, log in with mock username **user1** and password **demodemo**. This project is part of course ELEC-C9822 Design Thinking and Advanced Prototyping at Aalto University.

**Tech stack**: Go, PostgreSQL, Cloudflare R2, Docker

## What I learned
- Design data flows between a physical device and a web client
- Develop and architect a backend server in Go and Gin framework
- Implement WebSocket real-time updates using a Go channel-based hub that broadcasts device events to web clients
- Adapt endpoint response format to accommodate physical hardware constraints (for example, using custom HTTP headers instead of the body where possible to save device power on reading and parsing)
- Handle user timezones when calculating daily statistics
- Implement cookie-based JWT authentication for a web client hosted on a different domain
- Work with S3-compatible cloud object storage using the AWS SDK to generate presigned URLs for uploading image files

## Features

**Device**
- **Two-step pairing:** The device announces itself, the user confirms in the web client and the device then confirms. See the [Pairing Flow](#pairing-flow).
- **Activity sync:** The device sends batches of `coffee`, `water` and `break` events at a fixed interval. The server validates them and calculates the time since the previous event of the same type.
- **Rule updates:** After the user changes habit rules, the next sync response tells the device to fetch them (`Rules-Need-Update` header).
- **Pet avatars:** The device downloads the pet's avatar for its current mood as a 200x200 RGB565 bitmap.

**Web app**
- **Dashboard statistics:** Daily, weekly and monthly summaries: total coffee intakes, average break interval and average water interval.
- **Pet mood:** Recalculated after every sync from the user's habit rules. The pet is `happy` if all three habits are met, `sad` if none are, and `neutral` otherwise. Each result is saved to a mood history.
- **Customizable habit rules:** Water interval, coffee limit, break interval, waking hours and timezone.
- **Custom pet avatars:** Users upload one image per mood directly to Cloudflare R2 through a presigned URL.
- **Real-time updates:** Device discovery, pairing, syncs and new stats are pushed over a websocket so the dashboard doesn't need to poll.
- **Device management:** List, pair and remove devices.
- **Account authentication:** Passwords are hashed with `bcrypt`. Sessions use a JWT in an `HttpOnly`, `Secure` cookie that is valid for 7 days.
- **Automatic migrations:** The schema is created and updated when the server starts.

## Build & Run

The API is deployed at `https://coffeebud-server.fly.dev`

### Run locally

1. Create `.env` file

    Copy the example file and rename to `.env` then fill in the values:
    
    | Variable            | Required | Description                                                                                 |
    | ------------------- | -------- | -------------------------------------------------------------------------------------------- |
    | `POSTGRES_DB`       | yes      | Database name. The default `coffeebud_db` works                                             |
    | `POSTGRES_USER`     | yes      | Database user to create                                                                     |
    | `POSTGRES_PASSWORD` | yes      | Password for that user                                                                      |
    | `DATABASE_URL`      | yes      | Connection string. The default builds it from the three variables above and needs no change |
    | `ALLOWED_ORIGIN`    | yes      | Exact origin of the web client, for example `http://localhost:5173` |
    | `JWT_SECRET`        | yes      | Secret used to sign session tokens. Without it every protected request returns `401`  |
    | `COOKIE_NAME`       | yes      | Name of the session cookie. The default `coffeebud_session` works                     |
    | `R2_ACCESS_KEY_ID`  | no       | Cloudflare R2 access key. Only needed for avatar uploads                              |
    | `R2_ACCESS_SECRET`  | no       | Cloudflare R2 secret. Only needed for avatar uploads                                  |
    | `R2_ENDPOINT`       | no       | R2 S3-compatible endpoint, for example `https://<account_id>.r2.cloudflarestorage.com`|
    | `R2_ASSET_URL`      | no       | Public base URL for saved pet avatars. Unset rejects avatar uploads |
    
    Generate a value for `JWT_SECRET` with:
    
    ```bash
    openssl rand -hex 32
    ```

2. Start the containers

    This starts two containers: a PostgreSQL database and the API server on port `8080`. The server applies the database migrations automatically at startup.
    ```bash
    docker compose up --build # Add `-d` to run in the background
    ```

    The API is now available at `http://localhost:8080/api`

## Architecture

### Request flow

```
Request → Gin router (main.go)
        → Middleware (CORS, error handler, auth for web routes)
        → Handler 
        → Repository → PostgreSQL 
        → Response wrapper (middleware.SuccessResponse / ErrorHandler)
```

- **Handlers** don't contain SQL. They bind input, map errors to status codes and build the response.
- **Repositories** hold all SQL queries. `CalculateMood` and `AddActivity` also hold the habit rules and interval logic.
- **Websocket events** are sent from handlers through `hub.Broadcast`.
- **Migrations** run automatically when the server starts. 

### Project structure

```bash
coffee-bud/
├── cmd/api/                # Entry point: init and server start
├── internal/
│   ├── database/           # Database connection and automatic migrations on startup
│   ├── handlers/           # HTTP layer: parse request, call repository, write response
│   ├── middleware/         # Session cookie auth, rate limiting, response wrapper, error handler
│   ├── models/             # Shared structs (User, Device, Config, ...)
│   ├── r2/                 # Presigned upload URLs for Cloudflare R2
│   ├── repositories/       # Data layer: SQL queries, mood and interval calculation
│   ├── server/             # Routes, CORS and middleware setup
│   ├── session/            # JWT issue/verification, cookie and in-memory session store
│   ├── utils/              # Date and timezone helpers
│   └── websocket/          # Hub that broadcasts events to web clients
└── migrations/             # SQL migrations, applied in order at startup
```

### Database schema
<img width="1730" height="871" alt="coffeebud-schema" src="https://github.com/user-attachments/assets/783acf75-fa46-4bff-a0e1-1176f24670fd" />


## API Overview

All REST endpoints are under `/api` while the websocket endpoint is `/ws`. Request and response bodies are JSON, except the avatar bitmap endpoint which returns a binary file. Timestamps use [RFC3339](https://www.rfc-editor.org/rfc/rfc3339.html).

### Response format

Every JSON response uses the same wrapper:

| Field     | Type    | Description                                         |
| --------- | ------- | --------------------------------------------------- |
| `code`    | int     | HTTP status code                                    |
| `success` | boolean | `true` for successful responses                     |
| `data`    | any     | Returned on success. Omitted when there is no data  |
| `error`   | string  | Returned on failure. Omitted on success             |

```json
{ "code": 200, "success": true, "data": {} }
```

```json
{ "code": 404, "success": false, "error": "device doesn't exist" }
```

### Authentication

The API has two kinds of clients and each authenticates differently:
- The physical device is identified only by `:deviceId`
- The web client authenticates with session cookie.

  `POST /api/auth/login` sets an `HttpOnly` JWT cookie. Its name comes from the `COOKIE_NAME` environment variable.
  - The session is valid for 7 days.
  - Sessions are stored in server memory so every session is invalidated when the server restarts. The user then needs to log in again.
  - The cookie is `Secure` and `SameSite=None` so it is only sent over HTTPS.
  - Browser requests must include credentials, for example `fetch(url, { credentials: "include" })`.
  - The server only accepts cross-origin requests from the origin set in `ALLOWED_ORIGIN` environment variable.
  
  Requests to a protected endpoint without a valid cookie return `401`.

### Common status codes

| Code  | Meaning                                                           |
| ----- | ----------------------------------------------------------------- |
| `400` | Request body, path or query parameters are not in the expected format |
| `401` | Missing or invalid session cookie                                 |
| `404` | Resource not found                                                |
| `409` | Conflict such as a username or device that is already taken      |
| `500` | The server can't complete the action. Likely a database or storage problem |

### Endpoint summary

| Method | Path                                 | Client | Auth   | Purpose                  |
| ------ | ------------------------------------ | ------ | ------ | ------------------------ |
| POST   | `/api/sync/:deviceId`                | Device | None   | Start or confirm pairing |
| PUT    | `/api/sync/:deviceId`                | Device | None   | Sync activity events     |
| GET    | `/api/sync/:deviceId/configs`        | Device | None   | Get habit rules          |
| GET    | `/api/sync/:deviceId/avatars/:mood`  | Device | None   | Get avatar bitmap        |
| POST   | `/api/auth/register`                 | Web    | None   | Create account           |
| POST   | `/api/auth/login`                    | Web    | None   | Log in and set cookie    |
| POST   | `/api/auth/logout`                   | Web    | None   | Clear session            |
| GET    | `/api/auth/validate`                 | Web    | Cookie | Check session            |
| GET    | `/api/devices`                       | Web    | Cookie | List paired devices      |
| POST   | `/api/devices/pair/:deviceId`        | Web    | Cookie | Pair a device            |
| DELETE | `/api/devices/:deviceId`             | Web    | Cookie | Remove a device          |
| GET    | `/api/configs`                       | Web    | Cookie | Get habit rules          |
| POST   | `/api/configs`                       | Web    | Cookie | Update habit rules       |
| GET    | `/api/pet/avatars`                   | Web    | Cookie | Get pet and mood avatar URLs  |
| GET    | `/api/pet/avatars/presign`           | Web    | Cookie | Get pet mood avatar upload URL    |
| POST   | `/api/pet/avatars`                   | Web    | Cookie | Save pet mood avatar URLs         |
| GET    | `/api/activities`                    | Web    | Cookie | List activity events     |
| GET    | `/api/stat/daily`                    | Web    | Cookie | Daily stats              |
| GET    | `/api/stat/weekly`                   | Web    | Cookie | Weekly stats             |
| GET    | `/api/stat/monthly`                  | Web    | Cookie | Month-to-date stats      |
| GET    | `/ws`                                | Web    | Cookie | Real-time events         |

## Device API

### Pairing flow

A device must be paired to a user account before it can sync data.

1. The device calls `POST /api/sync/:deviceId`. The server doesn't know the device yet and returns `202`. The web app is notified over the websocket (`NEW_DEVICE`) and shows the device to the user.
2. The user confirms in the web app, which calls `POST /api/devices/pair/:deviceId`. The device is now linked to the user's account with status `pending`.
3. The device calls `POST /api/sync/:deviceId` again and gets `201`. The device is now `confirmed`, and the web app is notified (`DEVICE_PAIRED`).

Until step 3, the device should repeat `POST` at an interval and keep getting `202`. After `201`, it starts sending data with `PUT /api/sync/:deviceId`.

Two cases to handle on the device:

- `POST` returns `409`: the device is already paired. Go straight to syncing.
- `PUT` returns `404`: the device is not registered, either because it was never paired or because the user removed it. Start again from step 1.

### Endpoints

<details>
<summary><code>POST</code> <code>/api/sync/:deviceId</code> - Start or confirm pairing</summary>

**Query param:** `battery` - integer battery level. If omitted, the last reported level is kept (or `0` if none was ever reported).

**Body:** empty

**Response:**

| Code  | Description                                                                 |
| ----- | --------------------------------------------------------------------------- |
| `202` | Device is unknown. Waiting for the user to pair it in the web app (step 1)  |
| `201` | Pairing confirmed (step 3). `data` is the device                            |
| `400` | `battery` is not an integer                                                 |
| `409` | Device is already paired and confirmed                                      |
| `500` | Server can't complete the action. Likely a database problem                 |

**Example `202` response:**

```json
{ "code": 202, "success": true, "data": "DEV-0001" }
```

**Example `201` response:**

```json
{
    "code": 201,
    "success": true,
    "data": {
        "device_id": "DEV-0001",
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "status": "confirmed",
        "battery_level": 50,
        "last_sync_time": "2026-05-22T18:20:00Z",
        "paired_time": "2026-05-22T18:20:00Z"
    }
}
```

**Example request:**

```bash
curl -X POST "https://coffeebud-server.fly.dev/api/sync/DEV-0001?battery=50" -i
```

</details>

<details>
<summary><code>PUT</code> <code>/api/sync/:deviceId</code> - Sync activity events</summary>

Sends the activity events recorded since the last sync. Each call also updates the device's battery level and last sync time, recalculates the pet's mood and notifies the web client via websocket (`DEVICE_UPDATED` then `DATA_UPDATED`).

**Query param:** `battery` - integer battery level. If omitted, the last reported level is kept (or `0` if none was ever reported).

**Body:** JSON array of activity events. `null` means there are no new events and is treated like an empty array `[]`: the device and the mood are still updated.

| Field       | Type   | Required | Description                                          |
| ----------- | ------ | -------- | ---------------------------------------------------- |
| `type`      | string | yes      | Valid options: `coffee`, `water`, `break`                    |
| `timestamp` | string | yes      | When the activity happened in RFC3339 format        |

Other fields (`device_id`, `user_id`, `interval_since_last`) are ignored. The server sets the user from the device and calculates the interval itself.

**Response:**

| Code  | Description                                                                               |
| ----- | ----------------------------------------------------------------------------------------- |
| `200` | Data stored. `data` is the pet's current mood                                             |
| `400` | `battery` is not an integer or the body is not a valid list of events (missing field, unknown `type`, bad timestamp) |
| `404` | Device is not registered                                                                  |
| `500` | Server can't complete the action. Likely a database problem                               |

**Custom headers on a `200` response:**

| Header              | Value          | Description                                                                                       |
| ------------------- | -------------- | ------------------------------------------------------------------------------------------------- |
| `Rules-Need-Update` | `"0"` or `"1"` | `"1"` on the first sync after pairing and on the first sync after the user changes habit rules. Fetch the new rules with `GET /api/sync/:deviceId/configs`. The server sends `"1"` only once per change |

**Example request:**

```bash
curl -X PUT "https://coffeebud-server.fly.dev/api/sync/DEV-0001?battery=80" \
     -i -H "Content-Type: application/json" \
     -d '[
           { "type": "water",  "timestamp": "2026-05-22T17:24:56Z" },
           { "type": "coffee", "timestamp": "2026-05-22T17:30:10Z" }
         ]'
```

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "device_id": null,
        "happy_avatar_url": "",
        "neutral_avatar_url": "",
        "sad_avatar_url": "",
        "mood": "neutral",
        "last_update_time": "2026-05-22T18:26:13Z"
    }
}
```
</details>

<details>
<summary><code>GET</code> <code>/api/sync/:deviceId/configs</code> - Get habit rules</summary>

Returns the habit rules of the user who owns the device. Call it when `Rules-Need-Update` is `"1"`.

**Response:**

| Code  | Description                                                 |
| ----- | ----------------------------------------------------------- |
| `200` | Rules returned                                              |
| `404` | Device doesn't exist                                        |
| `500` | Server can't complete the action. Likely a database problem |

**Fields:**

| Field            | Description                                                    |
| ---------------- | -------------------------------------------------------------- |
| `water_interval` | Target maximum average time between water breaks in minutes   |
| `coffee_limit`   | Maximum number of coffees per day                              |
| `break_interval` | Target maximum average time between breaks in minutes         |
| `wakeup_time`    | Start of the user's day. Only the time part is meaningful      |
| `sleep_time`     | End of the user's day. Only the time part is meaningful        |
| `timezone`       | IANA timezone of the user, for example `Europe/Helsinki`       |
| `now_timestamp`  | Current server time which the device can use to set its clock |

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "device_id": "DEV-0001",
        "water_interval": 45,
        "coffee_limit": 6,
        "break_interval": 120,
        "last_update_time": "2026-05-18T08:39:03.249219Z",
        "wakeup_time": "0000-01-01T09:00:00Z",
        "sleep_time": "0000-01-01T22:00:00Z",
        "timezone": "Europe/Helsinki",
        "now_timestamp": "2026-05-22T18:26:13.829309864+03:00"
    }
}
```

</details>

<details>
<summary><code>GET</code> <code>/api/sync/:deviceId/avatars/:mood</code> - Get pet avatar</summary>

Returns the avatar image of the pet assigned to the device for the given mood. The server fetches the image from storage and passes it through.

| Path parameter | Description                          |
| -------------- | ------------------------------------ |
| `mood`         | Valid options: `happy`, `neutral`, `sad`     |

**Response:**

| Code  | Description                                                                   |
| ----- | ----------------------------------------------------------------------------- |
| `200` | Image returned. The body is the binary file            |
| `400` | `mood` is not `happy`, `neutral` or `sad`                                     |
| `404` | Device doesn't exist or isn't assigned to a pet |
| `500` | Server can't complete the action. Likely a database problem |
| `503` | The image could not be fetched from storage                                   |

A successful response is a 200x200 bitmap ([example](https://coffeebud-assets.linhvo.me/default-sad.bmp)).

**Example request:**

```bash
curl "https://coffeebud-server.fly.dev/api/sync/DEV-0001/avatars/happy" -o happy.bmp
```

</details>

## Web Client API

### WebSocket (cookie required)

<details>
<summary><code>GET</code> <code>/ws</code> - Real-time events</summary>

Upgrades to a websocket connection. Use it to update the dashboard without polling. The server only pushes messages. Anything the client sends is ignored but a message that isn't valid JSON closes the connection.

**Response:**

| Code  | Description                    |
| ----- | ------------------------------ |
| `101` | Connection upgraded            |
| `401` | Not logged in                  |
| `500` | Upgrade to websocket failed    |

**Message format:**

```json
{ "event_type": "NEW_DEVICE", "event_data": {} }
```

**Events:**

| `event_type`     | Sent when                                                              | `event_data`                                              |
| ---------------- | ---------------------------------------------------------------------- | --------------------------------------------------------- |
| `NEW_DEVICE`     | An unknown device calls `POST /api/sync/:deviceId`                     | Device (only `device_id` and `battery_level` are filled)  |
| `DEVICE_PAIRED`  | A device the user has paired completes its `POST /api/sync/:deviceId`  | Device (all fields)                                       |
| `DEVICE_UPDATED` | A device calls `PUT /api/sync/:deviceId`, after the device is updated and its events are stored | Device (all fields)        |
| `DATA_UPDATED`   | A sync has stored its events and the pet's mood has been recalculated  | Daily object for today                                    |

**Example message:**

```json
{
    "event_type": "DEVICE_UPDATED",
    "event_data": {
        "device_id": "DEV-0001",
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "status": "confirmed",
        "battery_level": 80,
        "last_sync_time": "2026-05-22T18:26:13Z",
        "paired_time": "2026-05-22T18:20:00Z"
    }
}
```

</details>

### Auth

<details>
<summary><code>POST</code> <code>/api/auth/register</code> - Create account (no cookie needed)</summary>

Creates the user, default habit rules (see [Habit Rules](#habit-rules-cookie-required)) and a default pet.

**Body:**

| Field      | Type   | Required | Description                                                         |
| ---------- | ------ | -------- | ------------------------------------------------------------------- |
| `username` | string | yes      | Unique. 3 to 50 characters                                          |
| `password` | string | yes      | Stored as a bcrypt hash. 8 to 72 bytes (bcrypt limit)               |
| `timezone` | string | no       | IANA timezone, for example `Europe/Helsinki`. If omitted, UTC is used |

**Response:**

| Code  | Description                                                                  |
| ----- | ---------------------------------------------------------------------------- |
| `201` | User created                                                                 |
| `400` | Body is not valid JSON, a field is missing or out of range or `timezone` is not an IANA zone |
| `409` | Username already exists                                                      |
| `429` | Too many requests                                                            |
| `500` | Server can't complete the action. Likely a database or password hashing problem |

**Example response:**

```json
{
    "code": 201,
    "success": true,
    "data": {
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "username": "user1",
        "password": "",
        "timezone": "",
        "created_at": "2026-05-22T18:20:00Z"
    }
}
```

</details>

<details>
<summary><code>POST</code> <code>/api/auth/login</code> - Log in (no cookie needed)</summary>

Sets the session cookie on success.

**Body:**

| Field      | Type   | Required |
| ---------- | ------ | -------- |
| `username` | string | yes      |
| `password` | string | yes      |

**Response:**

| Code  | Description                                                       |
| ----- | ----------------------------------------------------------------- |
| `200` | Logged in. `data` is the username. The session cookie is set      |
| `400` | Body is not valid JSON or a field is missing                     |
| `401` | Invalid username or password                                      |
| `429` | Too many requests                                                 |
| `500` | Server can't complete the action. Likely a problem setting the cookie |

**Example response:**

```json
{ "code": 200, "success": true, "data": "user1" }
```

</details>

<details>
<summary><code>POST</code> <code>/api/auth/logout</code> - Log out (no cookie needed)</summary>

Ends the session and clears the cookie. 

**Example response:**

```json
{ "code": 200, "success": true }
```

</details>

<details>
<summary><code>GET</code> <code>/api/auth/validate</code> - Check session</summary>

Checks whether the session cookie is present and still valid. Sessions are kept in memory so a server restart invalidates them.

**Response:**

| Code  | Description                         |
| ----- | ----------------------------------- |
| `200` | Session is valid                    |
| `401` | Cookie missing or session not valid |

**Example response:**

```json
{ "code": 200, "success": true, "data": { "authenticated": true } }
```

</details>

### Devices (cookie required)

<details>
<summary><code>GET</code> <code>/api/devices</code> - List paired devices</summary>

Returns the devices paired to the logged-in user.

**Response:**

| Code  | Description                                                 |
| ----- | ----------------------------------------------------------- |
| `200` | Device list returned                                        |
| `401` | Not logged in                                               |
| `500` | Server can't complete the action. Likely a database problem |

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": [
        {
            "device_id": "DEV-0001",
            "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
            "status": "confirmed",
            "battery_level": 80,
            "last_sync_time": "2026-05-22T18:26:13Z",
            "paired_time": "2026-05-22T18:20:00Z"
        }
    ]
}
```

</details>

<details>
<summary><code>POST</code> <code>/api/devices/pair/:deviceId</code> - Pair a device</summary>

Links the device to the logged-in user with status `pending` and assigns it to the user's pet. The device becomes `confirmed` on its next `POST /api/sync/:deviceId`.

**Body:** empty

**Response:**

| Code  | Description                                                           |
| ----- | --------------------------------------------------------------------- |
| `200` | Device added. `data` is the device info                                    |
| `401` | Not logged in                                                         |
| `404` | User not found                                                        |
| `409` | Device is already claimed by a user                                   |
| `500` | Server can't complete the action. Likely a database problem           |

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "device_id": "DEV-0001",
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "status": "pending",
        "battery_level": 0,
        "last_sync_time": null,
        "paired_time": null
    }
}
```

</details>

<details>
<summary><code>DELETE</code> <code>/api/devices/:deviceId</code> - Remove a device</summary>

Removes the device and unassigns it from the pet. Activity events already recorded are kept. The device must pair again to resume syncing.

**Response:**

| Code  | Description                                                 |
| ----- | ----------------------------------------------------------- |
| `200` | Device removed                                              |
| `401` | Not logged in                                               |
| `404` | Device doesn't exist                                        |
| `500` | Server can't complete the action. Likely a database problem |

**Example response:**

```json
{ "code": 200, "success": true }
```

</details>

### Habit Rules (cookie required)

Each user has one set of habit rules. New accounts start with these defaults:

| Field            | Default |
| ---------------- | ------- |
| `water_interval` | `10` minutes   |
| `coffee_limit`   | `10` intakes    |
| `break_interval` | `120` minutes  |
| `wakeup_time`    | `08:00` |
| `sleep_time`     | `23:00` |

<details>
<summary><code>GET</code> <code>/api/configs</code> - Get habit rules</summary>

**Response:**

| Code  | Description                                 |
| ----- | ------------------------------------------- |
| `200` | Rules returned                              |
| `401` | Not logged in                               |
| `404` | Rules are not set or could not be retrieved |

**Fields:**

| Field            | Description                                                  |
| ---------------- | ------------------------------------------------------------ |
| `water_interval` | Target maximum average time between water breaks, in minutes |
| `coffee_limit`   | Maximum number of coffees per day                            |
| `break_interval` | Target maximum average time between breaks, in minutes       |
| `wakeup_time`    | Start of the user's day. Only the time of day is meaningful  |
| `sleep_time`     | End of the user's day. Only the time of day is meaningful    |
| `timezone`       | IANA timezone of the user                                    |
| `last_update_time` | When the rules were last changed                           |

`device_id` and `now_timestamp` are only meaningful on the device API endpoint. Ignore them here.

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "device_id": "",
        "water_interval": 45,
        "coffee_limit": 6,
        "break_interval": 120,
        "last_update_time": "2026-05-18T08:39:03.249219Z",
        "wakeup_time": "0000-01-01T09:00:00Z",
        "sleep_time": "0000-01-01T22:00:00Z",
        "timezone": "Europe/Helsinki",
        "now_timestamp": "0001-01-01T00:00:00Z"
    }
}
```

</details>

<details>
<summary><code>POST</code> <code>/api/configs</code> - Update habit rules</summary>

Updates the rules. Fields left out keep their current value. The paired device is told to fetch the new rules on its next sync (`Rules-Need-Update: 1`).

**Body:**

| Field            | Type    | Description                                                             |
| ---------------- | ------- | ----------------------------------------------------------------------- |
| `water_interval` | integer | Minutes                                                                 |
| `coffee_limit`   | integer | Coffee intakes per day                                                         |
| `break_interval` | integer | Minutes                                                                 |
| `wakeup_time`    | string  | RFC3339 timestamp. Only the time of day is used, for example `"0000-01-01T09:00:00Z"` |
| `sleep_time`     | string  | Same format as `wakeup_time`                                            |
| `timezone`       | string  | IANA timezone, for example `Europe/Helsinki`                            |

**Response:**

| Code  | Description                                                 |
| ----- | ----------------------------------------------------------- |
| `200` | Rules updated. `data` is empty                              |
| `400` | Body is not valid JSON, or a field has the wrong type or format |
| `401` | Not logged in                                               |
| `500` | Server can't complete the action. Likely a database problem |

**Example request body:**

```json
{
    "water_interval": 45,
    "coffee_limit": 6,
    "wakeup_time": "0000-01-01T09:00:00Z",
    "sleep_time": "0000-01-01T22:00:00Z",
    "timezone": "Europe/Helsinki"
}
```

</details>

### Pet Avatars (cookie required)

Avatars are 200x200 `.bmp` files, one per mood (`happy`, `neutral`, `sad`). Changing an avatar takes three steps:

1. Get a presigned upload URL for the mood.
2. Upload the image directly to storage with `PUT`.
3. Save the avatar URLs on the pet.

<details>
<summary><code>GET</code> <code>/api/pet/avatars/presign</code> - Get avatar upload URL</summary>

Returns a presigned storage URL for uploading one image. The URL expires after 15 minutes. The object key is `<user_id>/<mood>.bmp` so uploading again replaces the previous image for that mood.

**Query param:** `mood` (valid options: `happy`, `neutral`, `sad`)

**Response:**

| Code  | Description                                          |
| ----- | ---------------------------------------------------- |
| `200` | Upload URL returned                                  |
| `401` | Not logged in                                        |
| `500` | Failed to create the presigned URL (storage config)  |

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "upload_url": "https://<account>.r2.cloudflarestorage.com/coffeebud/4c26836b-.../happy.bmp?X-Amz-...",
        "object_key": "4c26836b-9422-407a-93c4-d8d034b5a8c3/happy.bmp"
    }
}
```

Upload the file by sending the raw bytes to `upload_url`:

```bash
curl -X PUT "<upload_url>" --data-binary @happy.bmp
```

The public URL of the uploaded image is `https://coffeebud-assets.linhvo.me/` followed by `object_key`. 
</details>

<details>
<summary><code>POST</code> <code>/api/pet/avatars</code> - Save avatar URLs</summary>

Saves the avatar URLs for the user's pet. All three fields replace the stored values so always send all three. URLs must be under `R2_ASSET_URL` environment variable.

**Body:**

```json
{
    "happy_avatar_url": "https://coffeebud-assets.linhvo.me/4c26836b-.../happy.bmp",
    "neutral_avatar_url": "https://coffeebud-assets.linhvo.me/4c26836b-.../neutral.bmp",
    "sad_avatar_url": "https://coffeebud-assets.linhvo.me/4c26836b-.../sad.bmp"
}
```

**Response:**

| Code  | Description                                   |
| ----- | --------------------------------------------- |
| `200` | Avatars updated. `data` is empty              |
| `400` | Body is not valid JSON or an avatar URL is not under the asset host |
| `401` | Not logged in                                 |
| `500` | Pet not found, or a database error            |

</details>

<details>
<summary><code>GET</code> <code>/api/pet/avatars</code> - Get pet and avatar URLs</summary>

Returns the pet's current state and avatar URLs.

**Response:**

| Code  | Description                                   |
| ----- | --------------------------------------------- |
| `200` | Pet returned                                  |
| `401` | Not logged in                                 |
| `500` | Pet not found, or a database error            |

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
        "device_id": "DEV-0001",
        "happy_avatar_url": "https://coffeebud-assets.linhvo.me/default-happy.bmp",
        "neutral_avatar_url": "https://coffeebud-assets.linhvo.me/default-neutral.bmp",
        "sad_avatar_url": "https://coffeebud-assets.linhvo.me/default-sad.bmp",
        "mood": "happy",
        "last_update_time": "2026-05-22T18:26:13Z"
    }
}
```

`device_id` is `null` when no device is assigned to the pet.

</details>

### Activities (cookie required)

<details>
<summary><code>GET</code> <code>/api/activities</code> - List activity events</summary>

Returns every activity event recorded for the user.

**Response:**

| Code  | Description                                                 |
| ----- | ----------------------------------------------------------- |
| `200` | Events returned                                             |
| `400` | Invalid user ID                                             |
| `401` | Not logged in                                               |
| `404` | User not found                                              |
| `500` | Server can't complete the action. Likely a database problem |

**Fields:**

| Field                 | Description                                                                                          |
| --------------------- | ---------------------------------------------------------------------------------------------------- |
| `device_id`           | Device that reported the event                                                                       |
| `type`                | `coffee`, `water` or `break`                                                                         |
| `timestamp`           | When the activity happened                                                                           |
| `interval_since_last` | Minutes since the previous event of the same type that day. Minutes since `wakeup_time` for the first event of the day |

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": [
        {
            "device_id": "DEV-0001",
            "user_id": "4c26836b-9422-407a-93c4-d8d034b5a8c3",
            "type": "water",
            "timestamp": "2026-05-22T17:24:56Z",
            "interval_since_last": 45
        }
    ]
}
```

</details>

### Statistics (cookie required)

All three endpoints take the same query param and return the same daily object.

**Query param:** `date` - required, format `YYYY-MM-DD`. Example: `?date=2026-05-12`

**How a day is calculated:**

- A day runs from `wakeup_time` to `sleep_time` in the user's timezone. For today, it ends at the current time.
- A day that hasn't started yet is returned empty: `total_coffee` is `0`, both averages are `null` and `avg_mood` is `""`.
- Each habit is either met or not met:
    - **Coffee** is met when the number of coffees is at most `coffee_limit`.
    - **Break** is met when the average break interval is at most `break_interval`.
    - **Water** is met when the average water interval is at most `water_interval`.
- A break or water habit with no recorded activity counts as not met.
- The mood is `happy` if all three are met, `sad` if none are met and `neutral` otherwise.
- An average interval includes the gap between the last activity and the end of the day (or now, for today) as one more interval.

**Daily object:**

| Field                | Description                                                                |
| -------------------- | -------------------------------------------------------------------------- |
| `date`               | The requested date at midnight UTC                                         |
| `total_coffee`       | Number of coffees in the day                                               |
| `avg_break_interval` | Average minutes between breaks. `null` if no break was recorded            |
| `avg_water_interval` | Average minutes between water breaks. `null` if no water was recorded      |
| `avg_mood`           | `happy`, `neutral` or `sad`. Empty if the day hasn't started               |

**Response codes (all three endpoints):**

| Code  | Description                                                   |
| ----- | ------------------------------------------------------------- |
| `200` | Stats returned                                                |
| `401` | Not logged in                                                 |
| `400` | `date` is missing or not in `YYYY-MM-DD` format |
| `500` | Server can't complete the action. Likely a database problem |

<details>
<summary><code>GET</code> <code>/api/stat/daily</code> - Stats for one day</summary>

`data` is one daily object.

**Example request:**

```
https://coffeebud-server.fly.dev/api/stat/daily?date=2026-05-12
```

**Example response:**

```json
{
    "code": 200,
    "success": true,
    "data": {
        "user_id": "00000000-0000-0000-0000-000000000000",
        "date": "2026-05-12T00:00:00Z",
        "total_coffee": 1,
        "avg_break_interval": 117,
        "avg_water_interval": 63,
        "avg_mood": "neutral"
    }
}
```

</details>

<details>
<summary><code>GET</code> <code>/api/stat/weekly</code> - Stats for one week</summary>

`data` is an array of 7 daily objects for Monday to Sunday of the week that contains `date`. Days after today are empty.

**Example request:**

```
https://coffeebud-server.fly.dev/api/stat/weekly?date=2026-05-12
```

</details>

<details>
<summary><code>GET</code> <code>/api/stat/monthly</code> - Stats for the month so far</summary>

`data` is an array of daily objects from the 1st of the month up to and including `date`. The array has one entry per day so `date=2026-05-12` returns 12 entries.

**Example request:**

```
https://coffeebud-server.fly.dev/api/stat/monthly?date=2026-05-12
```

</details>
