package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/vo2/activity"
)

func trailSegmentsCmd(cfg *config) *cobra.Command {
	var filePath string
	var activityIDFlag string
	var dateFlag string
	var sportFlag string
	var outputPath string
	var format string
	var tagFlags []string
	var elevationWindow float64
	var elevationHysteresis float64
	var epsilon float64
	var maxSegmentDist float64
	var minSegmentDist float64
	var movingThreshold float64
	var elevGainFlag int
	var elevLossFlag int

	cmd := &cobra.Command{
		Use:         "trail-segments [activityID|file]",
		Short:       "Export terrain-aligned segment summary for a trail workout",
		Long:        `Convert a FIT/GPX workout into a metadata block and chronological terrain-aligned segment CSV.`,
		Args:        cobra.MaximumNArgs(1),
		Annotations: map[string]string{"skipDBInit": "true"},
		Run: func(cmd *cobra.Command, args []string) {
			inputFile := filePath
			var activityID uuid.UUID
			hasActivityID := false

			if inputFile != "" && len(args) > 0 {
				log.Fatal("provide either an activity ID or --file, not both")
			}
			if inputFile == "" && len(args) == 1 {
				ext := strings.ToLower(filepath.Ext(args[0]))
				if ext == ".fit" || ext == ".gpx" {
					inputFile = args[0]
				} else {
					id, err := uuid.Parse(args[0])
					if err != nil {
						log.Fatalf("invalid activity ID or unsupported file: %v", err)
					}
					activityID = id
					hasActivityID = true
				}
			}
			if inputFile == "" && !hasActivityID {
				log.Fatal("provide an activity ID or --file path")
			}

			ctx := cmd.Context()

			var strideAct *stride.Activity
			var timeseries *stride.ActivityTimeseries
			var tags []*activity.ActivityTag
			var dbActivity *activity.EnduranceActivity

			if inputFile != "" {
				var err error
				strideAct, timeseries, err = parseTrailWorkoutFile(inputFile)
				if err != nil {
					log.Fatal(err)
				}
			} else {
				if err := cfg.ensureStore(); err != nil {
					log.Fatal(err)
				}

				activities, err := cfg.store.ListAthleteActivitiesEnduranceByIDs(ctx, []uuid.UUID{activityID})
				if err != nil {
					log.Fatal(err)
				}
				if len(activities) == 0 {
					log.Fatal("activity not found")
				}

				dbActivity = activities[0]
				tags, err = cfg.store.GetActivityTags(ctx, dbActivity.ID)
				if err != nil {
					log.Fatal(err)
				}
				timeseries, err = cfg.store.GetActivityWorkoutTimeseries(ctx, dbActivity)
				if err != nil {
					log.Fatal(err)
				}
				strideAct = &stride.Activity{
					Sport:     dbActivity.Sport,
					StartTime: dbActivity.StartTime,
				}
			}

			date := dateFlag
			if date == "" {
				if dbActivity != nil {
					date = activityLocalDate(dbActivity)
				} else if !timeseries.StartTime.IsZero() {
					date = timeseries.StartTime.Format("2006-01-02")
				}
			}

			sport := sportFlag
			if sport == "" {
				sport = exportSport(strideAct.Sport)
			}

			exportActivityID := activityIDFlag
			if exportActivityID == "" {
				if dbActivity != nil {
					exportActivityID = buildActivityID(date, dbActivity.Name, dbActivity.ID.String())
				} else {
					exportActivityID = buildFileActivityID(date, inputFile)
				}
			}

			options := stride.TrailWorkoutMetadataOptions{
				ActivityID: exportActivityID,
				Date:       date,
				Sport:      sport,
			}

			if dbActivity != nil {
				if dbActivity.ElevGain != nil {
					value := int(*dbActivity.ElevGain)
					options.TotalElevGainM = &value
				}
				if dbActivity.ElevLoss != nil {
					value := int(*dbActivity.ElevLoss)
					options.TotalElevLossM = &value
				}
			}
			if cmd.Flags().Changed("elev-gain") {
				if elevGainFlag >= 0 {
					value := elevGainFlag
					options.TotalElevGainM = &value
				} else {
					options.TotalElevGainM = nil
				}
			}
			if cmd.Flags().Changed("elev-loss") {
				if elevLossFlag >= 0 {
					value := elevLossFlag
					options.TotalElevLossM = &value
				} else {
					options.TotalElevLossM = nil
				}
			}

			tagNames := make([]string, 0, len(tags)+len(tagFlags))
			for _, tag := range tags {
				tagNames = append(tagNames, tag.Name)
			}
			tagNames = append(tagNames, tagFlags...)
			applyMetadataTags(&options, tagNames)

			segmentationConfig := stride.TrailSegmentationConfig{
				ElevationWindowM:       elevationWindow,
				ElevationHysteresisM:   elevationHysteresis,
				RDLEpsilonM:            epsilon,
				MaxSegmentDistM:        maxSegmentDist,
				MinSegmentDistM:        minSegmentDist,
				MovingSpeedThresholdMS: movingThreshold,
			}
			if cmd.Flags().Changed("max-len") {
				segmentationConfig.LongWorkoutMaxSegmentDistM = maxSegmentDist
			}

			result, err := stride.SegmentTrailWorkout(strideAct, timeseries, segmentationConfig, options)
			if err != nil {
				log.Fatal(err)
			}
			if err := stride.ValidateTrailWorkout(result); err != nil {
				log.Fatal(err)
			}

			var output string
			switch strings.ToLower(format) {
			case "", "combined":
				output, err = result.Render()
			case "csv":
				output, err = result.CSV()
			case "json":
				var data []byte
				data, err = json.MarshalIndent(result, "", "  ")
				if err == nil {
					output = string(data) + "\n"
				}
			default:
				log.Fatalf("unsupported format: %s", format)
			}
			if err != nil {
				log.Fatal(err)
			}

			if outputPath != "" {
				if err := os.WriteFile(outputPath, []byte(output), 0o644); err != nil {
					log.Fatal(err)
				}
				return
			}

			fmt.Print(output)
		},
	}

	cmd.Flags().StringVar(&filePath, "file", "", "Path to a .fit or .gpx file")
	cmd.Flags().StringVar(&activityIDFlag, "activity-id", "", "Override exported activity_id")
	cmd.Flags().StringVar(&dateFlag, "date", "", "Override activity date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&sportFlag, "sport", "", "Override activity sport")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Write output to file instead of stdout")
	cmd.Flags().StringVar(&format, "format", "combined", "Output format: combined, csv, json")
	cmd.Flags().StringArrayVar(&tagFlags, "tag", nil, "Metadata tag key=value (repeatable)")
	cmd.Flags().Float64Var(&elevationWindow, "window", 0, "Elevation smoothing window in meters (default 20)")
	cmd.Flags().Float64Var(&elevationHysteresis, "hysteresis", 0, "Elevation gain/loss deadband in meters (default 3)")
	cmd.Flags().Float64Var(&epsilon, "epsilon", 0, "RDP elevation tolerance in meters (default 18)")
	cmd.Flags().Float64Var(&maxSegmentDist, "max-len", 0, "Maximum segment length in meters (default 600, 750 above 35 km)")
	cmd.Flags().Float64Var(&minSegmentDist, "min-dist", 0, "Minimum segment length in meters (default 100)")
	cmd.Flags().Float64Var(&movingThreshold, "moving-threshold", 0, "Moving speed threshold in m/s (default 0.5)")
	cmd.Flags().IntVar(&elevGainFlag, "elev-gain", -1, "Override authoritative elevation gain in meters (-1 ignores activity summary)")
	cmd.Flags().IntVar(&elevLossFlag, "elev-loss", -1, "Override authoritative elevation loss in meters (-1 ignores activity summary)")

	return cmd
}

func parseTrailWorkoutFile(path string) (*stride.Activity, *stride.ActivityTimeseries, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}

	switch strings.ToLower(filepath.Ext(path)) {
	case ".fit":
		return stride.ParseFITFileFromMemory(data)
	case ".gpx":
		return stride.ParseGPXFileFromMemory(data)
	default:
		return nil, nil, fmt.Errorf("unsupported file extension: %s", filepath.Ext(path))
	}
}

func activityLocalDate(act *activity.EnduranceActivity) string {
	start := act.StartTime
	if act.IanaTimezone != "" {
		if location, err := time.LoadLocation(act.IanaTimezone); err == nil {
			start = start.In(location)
			return start.Format("2006-01-02")
		}
	}
	if act.UTCOffset != nil {
		start = start.Add(time.Duration(*act.UTCOffset) * time.Second)
	}
	return start.Format("2006-01-02")
}

func exportSport(sport stride.Sport) string {
	return strings.ReplaceAll(string(sport), "-", "_")
}

func buildFileActivityID(date, path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	slug := slugify(base)
	if slug == "" {
		return buildActivityID(date, "", "")
	}
	if date != "" && !strings.HasPrefix(slug, date) {
		return date + "_" + slug
	}
	return slug
}

func buildActivityID(date, name, fallback string) string {
	slug := slugify(name)
	if slug != "" {
		if date != "" && !strings.HasPrefix(slug, date) {
			return date + "_" + slug
		}
		return slug
	}
	if fallback != "" {
		if date != "" {
			return date + "_" + fallback
		}
		return fallback
	}
	if date != "" {
		return date
	}
	return fallback
}

func slugify(value string) string {
	var builder strings.Builder
	lastUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
			builder.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore && builder.Len() > 0 {
			builder.WriteRune('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(builder.String(), "_")
}

func applyMetadataTags(options *stride.TrailWorkoutMetadataOptions, tags []string) {
	for _, raw := range tags {
		name := strings.TrimPrefix(strings.TrimSpace(raw), "#")
		key, value, ok := strings.Cut(name, "=")
		if !ok {
			continue
		}
		key = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(key)), "-", "_")
		value = strings.TrimSpace(value)

		switch key {
		case "surface_conditions":
			v := value
			options.SurfaceConditions = &v
		case "poles_used":
			if v, err := strconv.ParseBool(value); err == nil {
				options.PolesUsed = &v
			}
		case "rpe_1_to_10":
			if v, err := strconv.Atoi(value); err == nil {
				options.RPE1To10 = &v
			}
		case "right_peroneal_0_to_10":
			if v, err := strconv.Atoi(value); err == nil {
				options.RightPeroneal0To10 = &v
			}
		}
	}
}
