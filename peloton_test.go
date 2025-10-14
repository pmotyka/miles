package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"
)

type mockConfig struct {
	PelotonAPIBase    string
	PelotonUserID     string
	PelotonAPIPath    string
	PelotonTimezone   string
	PelotonPlatform   string
	PelotonSessionID  string
	PelotonOutputFile string
}

func TestFetchActivities_Success(t *testing.T) {
	// Setup mock server
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("test csv data"))
	}))
	defer ts.Close()

	file := "test_activities.csv"
	defer os.Remove(file)

	cfg := &Config{
		PelotonAPIBase:    ts.URL,
		PelotonUserID:     "/user/",
		PelotonAPIPath:    "/workouts?timezone=",
		PelotonTimezone:   "UTC",
		PelotonPlatform:   "web",
		PelotonSessionID:  "sessionid",
		PelotonOutputFile: file,
	}
	client := NewPelotonClient(cfg)
	if err := client.FetchActivities(); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "test csv data" {
		t.Errorf("expected file to contain 'test csv data', got %s", string(data))
	}
}

func TestFetchActivities_HTTPError(t *testing.T) {
	cfg := &Config{
		PelotonAPIBase:    "http://invalid",
		PelotonUserID:     "/user/",
		PelotonAPIPath:    "/workouts?timezone=",
		PelotonTimezone:   "UTC",
		PelotonPlatform:   "web",
		PelotonSessionID:  "sessionid",
		PelotonOutputFile: "should_not_exist.csv",
	}
	client := NewPelotonClient(cfg)
	if err := client.FetchActivities(); err == nil {
		t.Error("expected error, got nil")
	}
}

func TestSummarizeDistance_Success(t *testing.T) {
	file := "test_sum.csv"
	defer os.Remove(file)
	currentYear := strconv.Itoa(time.Now().Year())
	csvContent := "Workout Timestamp,Distance (mi)\n" +
		currentYear + "-01-01,10.5\n" +
		currentYear + "-02-01,5.5\n" +
		"2019-01-01,100.0\n"
	os.WriteFile(file, []byte(csvContent), 0644)

	cfg := &Config{PelotonOutputFile: file}
	client := NewPelotonClient(cfg)
	dist, err := client.SummarizeDistance()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if dist != 16.0 {
		t.Errorf("expected 16.0, got %v", dist)
	}
}

func TestSummarizeDistance_FileError(t *testing.T) {
	cfg := &Config{PelotonOutputFile: "does_not_exist.csv"}
	client := NewPelotonClient(cfg)
	_, err := client.SummarizeDistance()
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestSummarizeDistance_BadCSV(t *testing.T) {
	file := "bad.csv"
	defer os.Remove(file)
	os.WriteFile(file, []byte("bad,data\n1,2,3\n"), 0644)
	cfg := &Config{PelotonOutputFile: file}
	client := NewPelotonClient(cfg)
	_, err := client.SummarizeDistance()
	if err == nil {
		t.Error("expected error, got nil")
	}
}
