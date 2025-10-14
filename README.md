# Miles

A Go application that aggregates Peloton and Strava activity data, generates a summary JSON for Tidbyt, and uploads results to Google Cloud Storage with logging to Google Cloud Logging.

## Features
- Fetches activity data from Peloton and Strava APIs
- Summarizes distance for the current year
- Generates JSON output for Tidbyt devices
- Uploads results to Google Cloud Storage
- Logs events to Google Cloud Logging

## Project Structure
- `main.go`: Entry point and orchestration
- `peloton.go`: Peloton API client and CSV summarization
- `strava.go`: Strava API client
- `miles.go`: Core logic and utilities
- `cloud.go`, `logger.go`, etc.: Cloud storage and logging helpers
- `*_test.go`: Unit tests for each component

## Configuration
Set the following environment variables (or use a `.env` file):

### Peloton
- `PELOTON_API_BASE`
- `PELOTON_PLATFORM`
- `PELOTON_API_PATH`
- `PELOTON_USER_ID`
- `PELOTON_SESSION_ID`
- `PELOTON_TIMEZONE`
- `PELOTON_OUTPUT_FILE`

### Strava
- `STRAVA_API_BASE`
- `STRAVA_OAUTH_BASE`
- `STRAVA_REFRESH_TOKEN`
- `STRAVA_API_PATH`
- `STRAVA_API_GOALS_PATH`
- `STRAVA_CLIENT_ID`
- `STRAVA_CLIENT_SECRET`

### Google Cloud
- `GOOGLE_APPLICATION_CREDENTIALS`
- `GOOGLE_STORAGE_BUCKET`
- `GOOGLE_LOGGING_BUCKET`
- `GOOGLE_CLOUD_PROJECT_ID`

### Tidbyt
- `TIDBYT_OUTPUT_FILE`
- `TIDBYT_OUTPUT_FILE2`

## Usage
```sh
# Install dependencies
go mod tidy

# Run the application
go run main.go

# Run tests
go test -v ./...

# Generate a coverage report
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

## Testing
- Unit tests are provided for configuration loading, Peloton and Strava clients, data processing, and cloud operations.
- Mocks and temporary files are used to simulate API and file operations.
- Coverage reports can be generated as shown above.

## Dependencies
- [logrus](https://github.com/sirupsen/logrus) for logging
- [godotenv](https://github.com/joho/godotenv) for environment variable loading
- [cloud.google.com/go](https://pkg.go.dev/cloud.google.com/go) for GCP services

## License
MIT
