# Miles Aggregator

A Go application that aggregates cycling miles from Peloton and Strava APIs to display on a Tidbyt device.

## Features

- Fetches workout data from Peloton API
- Retrieves cycling statistics from Strava API
- Generates JSON output for Tidbyt display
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
   - See `GOOGLE_CLOUD_SETUP.md` for detailed instructions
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

# Build for Linux (for Docker)
make build-linux
```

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
