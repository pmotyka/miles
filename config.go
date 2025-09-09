package main

import (
	"os"

	"github.com/joho/godotenv"
	"github.com/sirupsen/logrus"
)

// Config holds all configuration values
type Config struct {
	// Peloton settings
	PelotonAPIBase    string
	PelotonUserID     string
	PelotonSessionID  string
	PelotonTimezone   string
	PelotonPlatform   string
	PelotonAPIPath    string
	PelotonOutputFile string

	// Strava settings
	StravaAPIBase      string
	StravaAPIPath      string
	StravaClientID     string
	StravaClientSecret string
	StravaRefreshToken string
	StravaOAuthBase    string

	// Google Cloud settings
	GoogleCredentials    string
	GoogleStorageBucket  string
	GoogleLoggingBucket  string
	GoogleCloudProjectID string

	// Output settings
	TidbytOutputFile string
}

// LoadConfig loads configuration from environment variables
func LoadConfig() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		logrus.Warn("No .env file found, using environment variables")
	}

	config := &Config{
		PelotonAPIBase:       os.Getenv("PELOTON_API_BASE"),
		PelotonUserID:        os.Getenv("PELOTON_USER_ID"),
		PelotonSessionID:     os.Getenv("PELOTON_SESSION_ID"),
		PelotonTimezone:      os.Getenv("PELOTON_TIMEZONE"),
		PelotonPlatform:      os.Getenv("PELOTON_PLATFORM"),
		PelotonAPIPath:       os.Getenv("PELOTON_API_PATH"),
		PelotonOutputFile:    os.Getenv("PELOTON_OUTPUT_FILE"),
		StravaAPIBase:        os.Getenv("STRAVA_API_BASE"),
		StravaAPIPath:        os.Getenv("STRAVA_API_PATH"),
		StravaClientID:       os.Getenv("STRAVA_CLIENT_ID"),
		StravaClientSecret:   os.Getenv("STRAVA_CLIENT_SECRET"),
		StravaRefreshToken:   os.Getenv("STRAVA_REFRESH_TOKEN"),
		StravaOAuthBase:      os.Getenv("STRAVA_OAUTH_BASE"),
		GoogleCredentials:    os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
		GoogleStorageBucket:  os.Getenv("GOOGLE_STORAGE_BUCKET"),
		GoogleLoggingBucket:  os.Getenv("GOOGLE_LOGGING_BUCKET"),
		GoogleCloudProjectID: os.Getenv("GOOGLE_CLOUD_PROJECT_ID"),
		TidbytOutputFile:     os.Getenv("TIDBYT_OUTPUT_FILE"),
	}

	// Set defaults
	if config.PelotonOutputFile == "" {
		config.PelotonOutputFile = "activities.csv"
	}
	if config.TidbytOutputFile == "" {
		config.TidbytOutputFile = "miles.json"
	}

	return config, nil
}
