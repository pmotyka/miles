# Mileage Progress Application Specification

## Purpose

The application aggregates cycling mileage from Peloton and Strava, then exposes the data in two ways:

1. A command-line automation mode that emits Tidbyt-compatible JSON.
2. A local graphical reporting mode that serves a single-page web app for exploring current-year progress, goals, and projections.

The implementation can be recreated in any language as long as it preserves the data contracts, calculations, runtime modes, and web UI behavior described here.

## Runtime Modes

### JSON / Automation Mode

Command shape:

```bash
./miles
./miles --force-refresh
```

Responsibilities:

- Load configuration from environment variables and optional `.env`.
- Refresh Peloton CSV data when forced or when the cache is older than 24 hours.
- Fetch Strava year-to-date ride totals.
- Compute current-year Peloton, Strava, and combined mileage.
- Write Tidbyt-compatible JSON to `miles.json`.
- Optionally upload `miles.json` to object storage.

### PNG Graph Mode

Command shape:

```bash
./miles --graph-only
./miles --graph-only --force-refresh
./miles --graph-only --graph-year=2026 --annual-goal=5000 --graph-output=progress.png
```

Responsibilities:

- Load cached Peloton and Strava activity history.
- Optionally refresh Strava activity history.
- Generate a PNG showing current-year Peloton, Strava, aggregate total, and annual goal pace.

### Web Reporting Mode

Command shape:

```bash
./miles --serve
./miles --serve --addr=127.0.0.1:8080
```

Responsibilities:

- Serve a single-page web application.
- Serve a JSON API at `/api/progress`.
- Let users toggle Peloton, Strava, and prediction series.
- Let users change the annual mileage goal.
- Let users refresh source activity history.
- Render a rich time-series chart with hover details and projection lines.

## Configuration

Read values from environment variables. A `.env` file may be loaded first if present.

### Peloton

| Variable | Purpose | Default |
| --- | --- | --- |
| `PELOTON_API_BASE` | Base Peloton API URL | required |
| `PELOTON_USER_ID` | Peloton user ID | required |
| `PELOTON_SESSION_ID` | Peloton browser session cookie value | required |
| `PELOTON_TIMEZONE` | Timezone query parameter | required |
| `PELOTON_PLATFORM` | Peloton API platform header | required |
| `PELOTON_API_PATH` | Workout CSV path | required |
| `PELOTON_OUTPUT_FILE` | Cached Peloton CSV file | `activities.csv` |

### Strava

| Variable | Purpose | Default |
| --- | --- | --- |
| `STRAVA_API_BASE` | Base Strava API URL | required |
| `STRAVA_API_PATH` | Athlete stats endpoint path | required |
| `STRAVA_CLIENT_ID` | OAuth client ID | required |
| `STRAVA_CLIENT_SECRET` | OAuth client secret | required |
| `STRAVA_REFRESH_TOKEN` | OAuth refresh token | required |
| `STRAVA_OAUTH_BASE` | OAuth token endpoint | required |
| `STRAVA_ACTIVITIES_API_PATH` | Athlete activities endpoint path | `/athlete/activities` |
| `STRAVA_ACTIVITIES_OUTPUT_FILE` | Cached Strava activities file | `strava-activities.json` |

### Output / Storage

| Variable | Purpose | Default |
| --- | --- | --- |
| `TIDBYT_OUTPUT_FILE` | Tidbyt JSON output file | `miles.json` |
| `GOOGLE_STORAGE_BUCKET` | Object storage bucket/container name | optional |
| `GOOGLE_APPLICATION_CREDENTIALS` | Object storage credentials path | optional |
| `GOOGLE_CLOUD_PROJECT_ID` | Cloud logging project ID | optional |
| `GOOGLE_LOGGING_BUCKET` | Cloud logging name | optional |

## Source Data

### Peloton CSV

Fetched from:

```text
PELOTON_API_BASE + PELOTON_USER_ID + PELOTON_API_PATH + PELOTON_TIMEZONE
```

Request headers:

```text
platform: PELOTON_PLATFORM
cookie: peloton_session_id=<PELOTON_SESSION_ID>
```

Required CSV columns:

- `Workout Timestamp`
- `Distance (mi)`

Timestamp format:

```text
YYYY-MM-DD HH:MM (TZ)
```

Parsing rule:

- Use the first 16 characters: `YYYY-MM-DD HH:MM`.
- Parse in local timezone.
- Ignore rows with missing, invalid, or non-positive distance.

### Strava OAuth

Token request:

```http
POST STRAVA_OAUTH_BASE
Content-Type: application/x-www-form-urlencoded

client_id=<id>&client_secret=<secret>&grant_type=refresh_token&refresh_token=<refresh-token>
```

Response requirement:

```json
{
  "access_token": "..."
}
```

### Strava Year-To-Date Stats

Used by automation JSON mode.

Request:

```http
GET STRAVA_API_BASE + STRAVA_API_PATH
Authorization: Bearer <access_token>
```

Required response field:

```json
{
  "ytd_ride_totals": {
    "distance": 2678271.0
  }
}
```

Distance is in meters and must be converted to miles:

```text
miles = meters * 0.000621371
```

### Strava Activity History

Used by graph and web reporting modes.

Request:

```http
GET STRAVA_API_BASE + STRAVA_ACTIVITIES_API_PATH
Authorization: Bearer <access_token>
```

Query parameters:

| Parameter | Meaning |
| --- | --- |
| `after` | Unix timestamp for start of year |
| `before` | Unix timestamp for start of following year |
| `page` | Page number starting at 1 |
| `per_page` | Use `200` |

Pagination rule:

- Continue fetching pages until a page returns zero activities.

Relevant activity fields:

```json
{
  "start_date": "2026-06-06T17:35:56Z",
  "distance": 76990.4,
  "type": "Ride",
  "sport_type": "Ride"
}
```

Filtering rule:

- Include activities whose `type` or `sport_type` contains `ride`, case-insensitive.
- Ignore activities with missing, invalid, or non-positive distance.
- Convert meters to miles.

## Cached Files

### `activities.csv`

Raw Peloton CSV cache.

### `strava-activities.json`

Cached Strava activities.

Schema:

```json
{
  "fetched_at": "2026-06-10T16:17:26-06:00",
  "year": 0,
  "activities": [
    {
      "start_date": "2026-06-06T17:35:56Z",
      "distance_miles": 47.84,
      "type": "Ride",
      "sport_type": "Ride"
    }
  ]
}
```

Rules:

- `year = 0` means the cache may contain multiple years.
- `year = YYYY` means the cache contains one year.
- Web prediction mode should prefer multi-year cache when available.

### `miles.json`

Tidbyt feed payload.

Schema:

```json
{
  "feed_url": "https://storage.example.com/bucket/miles.json",
  "title_image": "https://storage.example.com/bucket/bike.png",
  "title_text": "Bike Miles",
  "data": [
    {
      "title": "Peloton",
      "value": "286-15%",
      "color": "FF0000"
    },
    {
      "title": "Strava",
      "value": "1664-85%",
      "color": "FFA500"
    },
    {
      "title": "Total",
      "value": "1951",
      "color": "66FF00"
    }
  ]
}
```

## Core Data Model

Language-neutral model:

```text
MileageActivity
  date: DateTime
  distanceMiles: Float

MileagePoint
  dayOfYear: Integer
  cumulative: Float

SourceProgress
  name: String
  points: List<MileagePoint>
  total: Float
```

## Mileage Calculations

### Current-Year Peloton Total

Algorithm:

1. Read `activities.csv`.
2. Filter rows where parsed timestamp year equals current year.
3. Sum `Distance (mi)`.
4. Round to two decimal places.

### Source Progress

Input:

```text
List<MileageActivity>
```

Algorithm:

1. Group activities by `date.dayOfYear`.
2. Sum miles for each day.
3. Sort days ascending.
4. Build cumulative points.
5. Round cumulative values to two decimal places.

### Combined Progress

Input:

```text
SourceProgress...
```

Algorithm:

1. Convert each cumulative source progress back into daily deltas.
2. Sum daily deltas across sources.
3. Rebuild cumulative progress from summed daily miles.

### Goal Pace

For annual goal `G` and day `D` in a year with `N` days:

```text
goalPace[D] = G * D / N
```

Default annual goal:

```text
5000 miles
```

## Prediction Algorithm

Predictions are source-specific, then combined.

Inputs:

- Current-year activities for a source.
- Historical activities for the same source from prior years.
- Target year.
- Prediction start day.

Prediction start day:

```text
if target year < current year: last day of target year
if target year > current year: day 1
otherwise: current day of year
```

Algorithm:

1. Build current-year cumulative progress.
2. Let `currentAtStart` be current cumulative miles at prediction start day.
3. Group historical activities by year.
4. For each historical year:
   - Build cumulative progress.
   - Compute `historicalAtStart`.
   - Compute `shareAtStart = historicalAtStart / historicalFinalTotal`.
   - Estimate final total as `currentAtStart / shareAtStart`.
   - Compute the remaining-year shape:
     ```text
     remainingFraction[day] =
       (historicalCumulative[day] - historicalAtStart)
       / (historicalFinalTotal - historicalAtStart)
     ```
5. Use the median historical final estimate as projected final total.
6. For each future day:
   - Use the average historical remaining fraction for that day.
   - Project:
     ```text
     projected[day] =
       currentAtStart
       + (projectedFinal - currentAtStart) * averageRemainingFraction[day]
     ```
7. If no historical data exists, fall back to current-year pace:
   ```text
   projectedFinal = currentAtStart / (predictionStartDay / daysInYear)
   ```

Output:

```text
SourceProgress containing projected cumulative values for all days in year
```

## Web API

### `GET /`

Returns the single-page web app HTML.

### `GET /api/progress`

Query parameters:

| Parameter | Meaning | Default |
| --- | --- | --- |
| `year` | Year to report | current year |
| `goal` | Annual mileage goal | `5000` |
| `refresh` | `1` forces Strava activity refresh | false |

Response schema:

```json
{
  "year": 2026,
  "goal": 5000,
  "predictionStartDay": 161,
  "days": [
    {
      "date": "2026-01-01",
      "dayOfYear": 1,
      "peloton": 0,
      "strava": 85.02,
      "total": 85.02,
      "goal": 13.7,
      "projectedPeloton": 0,
      "projectedStrava": 85.02,
      "projectedTotal": 85.02
    }
  ],
  "totals": {
    "peloton": 286.42,
    "strava": 1664.21,
    "total": 1950.63
  },
  "projectedTotals": {
    "peloton": 511.49,
    "strava": 3772.9,
    "total": 4284.39
  }
}
```

Rules:

- `days` must include every day of the requested year.
- Actual cumulative values should remain flat after the latest actual activity date.
- Projected values may continue through year-end.
- All mileage values should be rounded to two decimal places in the API.

## Web UI Requirements

The web app should be a single-page application.

Required controls:

- Peloton checkbox.
- Strava checkbox.
- Prediction checkbox.
- Annual goal numeric input.
- Refresh button.

Required metrics:

- Selected total miles.
- Peloton miles or hidden state.
- Strava miles or hidden state.
- Goal progress percentage.
- When prediction is enabled, show current percentage and projected percentage.

Required chart behavior:

- Render current-year progress over time.
- Show annual goal pace line.
- Show Peloton line when enabled.
- Show Strava line when enabled.
- Show aggregate total line.
- Show prediction extensions when enabled.
- Use distinct line styles:
  - Total: strong solid line.
  - Peloton: dashed line.
  - Strava: dotted line.
  - Goal: dashed line.
  - Projection: lower-opacity extension lines.
- On hover, show date and mileage values for total, Peloton, Strava, and goal pace.
- For future dates with prediction enabled, tooltip values should use projected values.
- Chart should resize with the viewport.

Recommended charting library:

- Apache ECharts or equivalent.

The chart library may be replaced in another implementation, but it should support:

- Time-series line charts.
- Multiple series.
- Crosshair or axis hover tooltip.
- Dashed/dotted line styling.
- Responsive resize.
- Optional gradient area styling.

## Refresh UX

When refresh or initial load is active:

- Disable the refresh button.
- Change button text to `Refreshing` or `Loading`.
- Show a spinner on the button.
- Dim the chart.
- Show an overlay with:
  - spinner
  - loading title
  - loading explanation
  - animated progress bar

## PNG Graph Requirements

The PNG graph mode is optional for a reimplementation if the web app is the main target, but parity requires:

- Output a static PNG file.
- Plot current-year Peloton, Strava, total, and goal pace.
- Use high-contrast colors and distinct line styles.
- Include a legend with totals.
- Default output file: `mileage-progress.png`.

## Error Handling

Minimum behavior:

- Missing or invalid Peloton CSV should produce an actionable error.
- Missing Strava cache should trigger API refresh in graph/web modes when possible.
- Strava OAuth failures should surface the error response.
- Non-2xx Strava activity responses should include status code and response body.
- Web API errors should return non-2xx HTTP status with plain-text error message.
- Web UI should show the error in the status line.

## Verification Checklist

- JSON mode writes valid `miles.json`.
- Peloton current-year total matches CSV sum.
- Strava YTD total converts meters to miles correctly.
- Strava activity cache contains dated ride activities.
- `/api/progress?goal=5000` returns all days of the target year.
- Web toggles change visible series and totals.
- Prediction toggle shows and hides projected extensions.
- Refresh shows a clear loading state.
- Web app remains usable at common desktop browser sizes.
