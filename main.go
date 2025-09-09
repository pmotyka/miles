package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/sirupsen/logrus"
)

// Initialize the logger
var log = logrus.New()

func main() {
	log.Info("Starting miles aggregator")

	forceRefresh := flag.Bool("force-refresh", false, "Force refresh the data from Peloton and Strava.")
	flag.Parse()

	config, err := LoadConfig()
	if err != nil {
		log.Fatal("Error loading configuration:", err)
	}

	ctx := context.Background()
	cloudLogger, err := NewCloudLogger(ctx)
	if err != nil {
		log.Warn("Failed to initialize cloud logging:", err)
		cloudLogger = nil
	} else {
		defer cloudLogger.Close()
	}

	if err := run(ctx, config, cloudLogger, *forceRefresh); err != nil {
		log.Fatal("Application error:", err)
	}
}

func run(ctx context.Context, config *Config, cloudLogger *CloudLogger, forceRefresh bool) error {
	// Initialize clients
	pelotonClient := NewPelotonClient(config)
	stravaClient := NewStravaClient(config)
	tidbytGenerator := NewTidbytGenerator(config)

	// Check if we need to refresh Peloton data
	if forceRefresh || isFileOlderThan24Hours(config.PelotonOutputFile) {
		log.Infof("Refreshing Peloton data (file: %s)", config.PelotonOutputFile)
		if err := pelotonClient.FetchActivities(); err != nil {
			return fmt.Errorf("failed to fetch Peloton activities: %w", err)
		}
	} else {
		log.Infof("Using cached Peloton data (file: %s)", config.PelotonOutputFile)
	}

	// Get Peloton miles
	pelotonMiles, err := pelotonClient.SummarizeDistance()
	if err != nil {
		return fmt.Errorf("failed to summarize Peloton distance: %w", err)
	}

	// Get Strava miles
	stravaMiles, err := stravaClient.GetYearToDateMiles()
	if err != nil {
		return fmt.Errorf("failed to get Strava miles: %w", err)
	}

	// Generate Tidbyt JSON
	if err := tidbytGenerator.GenerateJSON(cloudLogger, pelotonMiles, stravaMiles); err != nil {
		return fmt.Errorf("failed to generate Tidbyt JSON: %w", err)
	}

	// Upload to Google Cloud Storage
	storageClient, err := NewStorageClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create storage client: %w", err)
	}
	defer storageClient.Close()

	if err := storageClient.UploadFile(ctx, config.TidbytOutputFile, config.GoogleStorageBucket); err != nil {
		return fmt.Errorf("failed to upload file to GCS: %w", err)
	}

	log.Info("Miles aggregation completed successfully")
	return nil
}
