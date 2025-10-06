package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"cloud.google.com/go/logging"
)

// CloudLogger wraps Google Cloud Logging client for reuse
type CloudLogger struct {
	client   *logging.Client
	logger   *logging.Logger
	hostname string
}

// NewCloudLogger creates a new CloudLogger instance
func NewCloudLogger(ctx context.Context) (*CloudLogger, error) {
	projectId := os.Getenv("GOOGLE_CLOUD_PROJECT_ID")
	if projectId == "" {
		return nil, errors.New("GOOGLE_CLOUD_PROJECT_ID not set")
	}

	// Check if credentials are properly configured
	if err := validateGoogleCredentials(); err != nil {
		return nil, fmt.Errorf("Google Cloud credentials validation failed: %w", err)
	}

	client, err := logging.NewClient(ctx, projectId)
	if err != nil {
		return nil, fmt.Errorf("failed to create logging client: %w", err)
	}

	logName := os.Getenv("GOOGLE_LOGGING_BUCKET")
	if logName == "" {
		logName = "miles" // default log name
	}

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	return &CloudLogger{
		client:   client,
		logger:   client.Logger(logName),
		hostname: hostname,
	}, nil
}

// Close closes the CloudLogger client
func (cl *CloudLogger) Close() error {
	return cl.client.Close()
}

// Log sends a log message to Google Cloud Logging
func (cl *CloudLogger) Log(message string, severity string) {
	var logSeverity logging.Severity
	switch severity {
	case "DEBUG":
		logSeverity = logging.Debug
	case "INFO":
		logSeverity = logging.Info
	case "WARNING":
		logSeverity = logging.Warning
	case "ERROR":
		logSeverity = logging.Error
	case "CRITICAL":
		logSeverity = logging.Critical
	default:
		logSeverity = logging.Default
	}

	cl.logger.Log(logging.Entry{
		Payload:  message,
		Severity: logSeverity,
		Labels:   map[string]string{"source": "miles", "host": cl.hostname},
	})
}

// validateGoogleCredentials checks if Google Cloud credentials are properly configured
func validateGoogleCredentials() error {
	// Check for service account key file
	if credFile := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); credFile != "" {
		if _, err := os.Stat(credFile); err != nil {
			return fmt.Errorf("credentials file not found: %s", credFile)
		}
		return nil
	}

	// Check for other authentication methods (ADC, Workload Identity, etc.)
	// These are automatically detected by the Google Cloud client libraries
	return nil
}