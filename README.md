# Miles Aggregator

A Go application that aggregates cycling miles from Peloton and Strava APIs to display on a Tidbyt device.

## Features

- Fetches workout data from Peloton API
- Retrieves cycling statistics from Strava API
- Generates JSON output for Tidbyt display
- Generates a PNG graph of current-year Peloton, Strava, and aggregate mileage progress
- Serves a local ECharts-powered single-page web app with interactive mileage toggles, local predictions, and hover details
- Uploads results to Google Cloud Storage
- Supports caching with 24-hour refresh cycle
- Kubernetes deployment ready

## Setup

1. Copy the environment template:
   ```bash
   cp .env.example .env
   ```

2. Fill in your API credentials in `.env`

3. Set up Google Cloud credentials:
   - Create a service account with Storage and Logging permissions
   - Download the JSON key file as `google_cloud.json`

## Usage

```bash
# Build the application
make build

# Run with force refresh
make run

# Run normally (uses cache if < 24 hours old)
./miles

# Generate the local mileage progress graph from cached Peloton and Strava data
./miles --graph-only

# Refresh Strava activity history and generate the graph
./miles --graph-only --force-refresh

# Generate a graph for one year with a custom annual goal
./miles --graph-only --graph-year=2026 --annual-goal=5000 --graph-output=2026-progress.png

# Run the local interactive web app
./miles --serve

# Run the web app on another port
./miles --serve --addr=127.0.0.1:8081

# Build for Linux (for Docker)
make build-linux
```

The graph uses `activities.csv` for Peloton rides and `strava-activities.json` for cached Strava rides. It writes `mileage-progress.png` by default and shows current-year cumulative Peloton miles, Strava miles, aggregate miles, and a dashed goal pace line for the annual goal.

The web app is available at `http://127.0.0.1:8080` by default. It uses the same cached data files and lets you include or exclude Peloton, Strava, and locally computed prediction lines in the browser. Predictions use prior-year activity patterns when available and do not call an external forecasting service. The chart UI uses Apache ECharts from jsDelivr for polished rendering, animation, and tooltips.

## Docker

```bash
# Build image
docker build -t miles .

# Run container
docker run --env-file .env miles
```

## Kubernetes

Deploy using the provided CronJob:

```bash
kubectl apply -f cronjob.yaml
```

## API Requirements

### Peloton
- User ID and Session ID from browser cookies
- Timezone setting

### Strava
- OAuth2 application with refresh token
- Athlete ID for stats endpoint

### Google Cloud
- Storage bucket for file uploads
- Cloud Logging for application logs
- Service account with appropriate permissions
