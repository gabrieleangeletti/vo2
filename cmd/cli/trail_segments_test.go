package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gabrieleangeletti/stride"
)

func TestApplyMetadataTags(t *testing.T) {
	options := stride.TrailWorkoutMetadataOptions{}

	applyMetadataTags(&options, []string{
		"#surface_conditions=dry_trail",
		"poles_used=true",
		"rpe_1_to_10=5",
		"right-peroneal_0_to_10=1",
		"poles_used=not-a-bool",
		"unknown=value",
	})

	if options.SurfaceConditions == nil || *options.SurfaceConditions != "dry_trail" {
		t.Fatalf("unexpected surface conditions: %v", options.SurfaceConditions)
	}
	if options.PolesUsed == nil || !*options.PolesUsed {
		t.Fatalf("unexpected poles used: %v", options.PolesUsed)
	}
	if options.RPE1To10 == nil || *options.RPE1To10 != 5 {
		t.Fatalf("unexpected rpe: %v", options.RPE1To10)
	}
	if options.RightPeroneal0To10 == nil || *options.RightPeroneal0To10 != 1 {
		t.Fatalf("unexpected right peroneal: %v", options.RightPeroneal0To10)
	}
}

func TestActivityIDAndSlugHelpers(t *testing.T) {
	if got := exportSport(stride.SportTrailRunning); got != "trail_running" {
		t.Fatalf("unexpected sport: %s", got)
	}
	if got := buildActivityID("2026-12-20", "Saint Lary Loop!", "id"); got != "2026-12-20_saint_lary_loop" {
		t.Fatalf("unexpected activity ID: %s", got)
	}
	if got := buildActivityID("", "Saint Lary Loop!", "id"); got != "saint_lary_loop" {
		t.Fatalf("unexpected activity ID without date: %s", got)
	}
	if got := buildFileActivityID("2026-12-20", "/tmp/Azet Test.fit"); got != "2026-12-20_azet_test" {
		t.Fatalf("unexpected file activity ID: %s", got)
	}
	if got := buildFileActivityID("2026-12-20", "/tmp/2026-12-20_file.gpx"); got != "2026-12-20_file" {
		t.Fatalf("unexpected prefixed file activity ID: %s", got)
	}
}

func TestParseTrailWorkoutFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "activity.gpx")
	data := `<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1" creator="test" xmlns="http://www.topografix.com/GPX/1/1">
  <trk><name>Trail Running</name><type>trail_running</type><trkseg>
    <trkpt lat="45.0000" lon="6.0000"><ele>500</ele><time>2026-12-20T09:00:00Z</time></trkpt>
    <trkpt lat="45.0001" lon="6.0000"><ele>510</ele><time>2026-12-20T09:00:10Z</time></trkpt>
  </trkseg></trk>
</gpx>`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	act, ts, err := parseTrailWorkoutFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if act.Sport != stride.SportTrailRunning {
		t.Fatalf("unexpected sport: %s", act.Sport)
	}
	if len(ts.Data) != 2 {
		t.Fatalf("unexpected point count: %d", len(ts.Data))
	}

	if _, _, err := parseTrailWorkoutFile(filepath.Join(dir, "activity.txt")); err == nil {
		t.Fatal("expected error for unsupported extension")
	}
}
