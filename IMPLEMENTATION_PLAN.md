# Miles Progress App Implementation Plan

## Completed Work

- [x] Reviewed the existing Go CLI
  - Confirmed it fetched Peloton CSV activity data.
  - Confirmed it fetched Strava year-to-date mileage totals.
  - Confirmed it generated `miles.json` for Tidbyt and uploaded to Google Cloud Storage.
  - Identified that Peloton had dated activity history, while Strava initially only had aggregate YTD totals.

- [x] Added mileage-over-time graph generation
  - Added Peloton CSV parsing by workout date.
  - Added cumulative mileage calculations by day of year.
  - Added `--graph-only`, `--graph-output`, `--graph-year`, and `--annual-goal` flags.
  - Generated `mileage-progress.png` locally.

- [x] Changed the graph to current-year goal tracking
  - Switched from historical Peloton-only comparison to current-year progress.
  - Added separate Peloton, Strava, aggregate total, and annual goal views.
  - Added a 5,000-mile annual goal pace line by default.

- [x] Added Strava activity history support
  - Added Strava activity API fetching for dated ride history.
  - Added local `strava-activities.json` caching.
  - Updated `.env.example` with Strava activity cache settings.
  - Updated `.gitignore` for generated graph/cache artifacts.

- [x] Improved graph readability
  - Added higher-contrast colors.
  - Added distinct line styles for total, Peloton, Strava, and goal.
  - Regenerated the PNG graph with clearer styling.

- [x] Added a local single-page web app
  - Added `--serve` mode.
  - Added a local `/api/progress` endpoint.
  - Built a browser UI for local mileage exploration.
  - Added toggles for Peloton, Strava, and predictions.
  - Added editable annual goal input.
  - Added hover details for values at a point in time.

- [x] Added local prediction support
  - Added prediction fields to the local progress API.
  - Used prior-year Peloton history from `activities.csv`.
  - Used cached prior-year Strava history when available.
  - Kept prediction computation local, without any external forecasting service.
  - Added a fallback pace projection when prior source history is unavailable.

- [x] Improved web app interaction and layout
  - Added a stronger refresh loading state.
  - Added refresh button spinner, chart dimming, loading overlay, and progress bar.
  - Changed the app layout to fill the browser viewport.
  - Reduced header, control, and metric card footprint so the graph gets more space.

- [x] Refactored the browser chart to Apache ECharts
  - Replaced the hand-drawn browser canvas chart with ECharts.
  - Added smoother rendering, richer tooltips, better axes, hover emphasis, and area styling.
  - Preserved the local Go server and local progress/prediction computation.
  - Documented that ECharts is currently loaded from jsDelivr.

- [x] Updated documentation and verification
  - Updated `README.md` with graph and web app usage.
  - Added tests for mileage parsing and graph rendering.
  - Verified with `go test ./...`.
  - Verified the app builds with `go build`.
  - Verified the local server and `/api/progress` endpoint respond successfully.

## Current Usage

```bash
# Build the binary
go build -o miles .

# Generate the PNG graph
./miles --graph-only

# Run the local web app
./miles --serve
```

Then open:

```text
http://127.0.0.1:8080
```

## Notes

- The mileage data and predictions are computed locally by the Go app.
- The web chart currently loads Apache ECharts from jsDelivr.
- A future improvement would be vendoring `echarts.min.js` into the repo so the web app works fully offline.
- This directory did not appear to contain `.git` metadata during the work, so no git commit was created from this workspace.
