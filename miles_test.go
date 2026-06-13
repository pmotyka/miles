package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPelotonActivitiesAndProgressAggregatesDailyCumulativeMileage(t *testing.T) {
	csvPath := writeTestActivitiesCSV(t, `Workout Timestamp,Distance (mi)
2024-01-01 08:00 (MDT),10.5
2024-01-01 18:00 (MDT),4.25
2024-01-03 09:30 (MDT),3
2025-01-02 07:00 (MDT),7
`)

	activities, err := loadPelotonActivities(csvPath, 2024)
	if err != nil {
		t.Fatalf("loadPelotonActivities returned error: %v", err)
	}
	if len(activities) != 3 {
		t.Fatalf("expected three 2024 activities, got %d", len(activities))
	}

	progress := buildSourceProgress("PELOTON", activities)
	if progress.Total != 17.75 {
		t.Fatalf("expected total 17.75, got %.2f", progress.Total)
	}
	if len(progress.Points) != 2 {
		t.Fatalf("expected 2 daily points, got %d", len(progress.Points))
	}
	if progress.Points[0].DayOfYear != 1 || progress.Points[0].Cumulative != 14.75 {
		t.Fatalf("unexpected first point: %+v", progress.Points[0])
	}
	if progress.Points[1].DayOfYear != 3 || progress.Points[1].Cumulative != 17.75 {
		t.Fatalf("unexpected second point: %+v", progress.Points[1])
	}
}

func TestRenderMileageProgressGraphWritesPNG(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "progress.png")
	peloton := SourceProgress{
		Name: "PELOTON",
		Points: []MileagePoint{
			{DayOfYear: 1, Cumulative: 10},
			{DayOfYear: 32, Cumulative: 22},
		},
		Total: 22,
	}
	strava := SourceProgress{
		Name: "STRAVA",
		Points: []MileagePoint{
			{DayOfYear: 2, Cumulative: 7},
			{DayOfYear: 61, Cumulative: 21},
		},
		Total: 21,
	}
	total := combineProgress("TOTAL", peloton, strava)

	if err := renderMileageProgressGraph(outputPath, 2024, 5000, peloton, strava, total); err != nil {
		t.Fatalf("renderMileageProgressGraph returned error: %v", err)
	}

	info, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("expected graph file to exist: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("expected graph file to be non-empty")
	}
}

func writeTestActivitiesCSV(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "activities.csv")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write test CSV: %v", err)
	}
	return path
}
