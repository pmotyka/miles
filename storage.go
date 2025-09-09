package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"cloud.google.com/go/storage"
	"github.com/sirupsen/logrus"
)

// StorageClient handles Google Cloud Storage operations
type StorageClient struct {
	client *storage.Client
}

// NewStorageClient creates a new Google Cloud Storage client
func NewStorageClient(ctx context.Context) (*StorageClient, error) {
	credentialsFile := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	if credentialsFile == "" {
		return nil, errors.New("GOOGLE_APPLICATION_CREDENTIALS environment variable is not set")
	}

	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create storage client: %w", err)
	}

	return &StorageClient{client: client}, nil
}

// Close closes the storage client
func (s *StorageClient) Close() error {
	return s.client.Close()
}

// UploadFile uploads a file to Google Cloud Storage
func (s *StorageClient) UploadFile(ctx context.Context, filename string, bucketName string) error {
	f, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}
	defer f.Close()

	wc := s.client.Bucket(bucketName).Object(filename).NewWriter(ctx)
	if _, err = io.Copy(wc, f); err != nil {
		return fmt.Errorf("failed to copy file to bucket: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("failed to close writer: %w", err)
	}

	logrus.Infof("File %s uploaded to bucket %s", filename, bucketName)
	return nil
}
