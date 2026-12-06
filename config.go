package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	inputPaths                                                                                 []string
	outputPath                                                                                 string
	outputDir                                                                                  string
	black, noFrame, noCamera, noLens, noShooting, noDate                                       bool
	overlayPosition                                                                            string
	preserveExif                                                                               bool
	frameRatio                                                                                 float64
	padTo                                                                                      string
	padRatio                                                                                   float64
	quality                                                                                    int
	exifMake, exifModel, exifLensMake, exifLensModel                                           string
	exifFocalLength, exifFocalLength35mm, exifFNumber, exifExposureTime, exifISO, exifDateTime string
}

type inputPathsFlag []string

func (paths *inputPathsFlag) String() string { return strings.Join(*paths, ", ") }
func (paths *inputPathsFlag) Set(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("input path cannot be empty")
	}
	*paths = append(*paths, path)
	return nil
}

func parseConfig(args []string, output io.Writer) (Config, error) {
	var cfg Config
	var paths inputPathsFlag
	fs := flag.NewFlagSet("go-exiframe", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.Usage = func() {
		fmt.Fprintln(output, "Usage of go-exiframe:")
		fmt.Fprintln(output, "\nRequired:")
		printFlagGroup(fs, output, "f")
		fmt.Fprintln(output, "\nOptional — output:")
		printFlagGroup(fs, output, "o", "out-dir", "quality", "preserve-exif")
		fmt.Fprintln(output, "\nOptional — image layout:")
		printFlagGroup(fs, output, "pad-to", "frame-ratio", "no-frame", "black", "overlay-position")
		fmt.Fprintln(output, "\nOptional — displayed information:")
		printFlagGroup(fs, output, "no-camera", "no-lens", "no-shooting", "no-date")
		fmt.Fprintln(output, "\nOptional — EXIF overrides:")
		printFlagGroup(fs, output, "exif-make", "exif-model", "exif-lens-make", "exif-lens-model", "exif-focal-length", "exif-focal-length-35mm", "exif-f-number", "exif-exposure-time", "exif-iso", "exif-date-time-original")
	}
	fs.Var(&paths, "f", "Path to an image file; repeat -f to process multiple images")
	fs.StringVar(&cfg.outputPath, "o", "", "Output JPEG path (single input only)")
	fs.StringVar(&cfg.outputDir, "out-dir", ".", "Output directory")
	fs.BoolVar(&cfg.black, "black", false, "Use black frame (default white)")
	fs.BoolVar(&cfg.noFrame, "no-frame", false, "Draw no border around the image")
	fs.BoolVar(&cfg.noCamera, "no-camera", false, "Omit camera make and model")
	fs.BoolVar(&cfg.noLens, "no-lens", false, "Omit lens make and model")
	fs.BoolVar(&cfg.noShooting, "no-shooting", false, "Omit shooting settings (focal length, aperture, exposure, ISO)")
	fs.BoolVar(&cfg.noDate, "no-date", false, "Omit shooting date and time")
	fs.StringVar(&cfg.overlayPosition, "overlay-position", "none", "Overlay position: none, full-width, top-left, top-right, bottom-left, bottom-right")
	fs.BoolVar(&cfg.preserveExif, "preserve-exif", false, "Preserve source JPEG EXIF metadata in output")
	fs.Float64Var(&cfg.frameRatio, "frame-ratio", defaultFrameRatio, "Frame width as a fraction of the shorter image side")
	fs.StringVar(&cfg.padTo, "pad-to", "", "Add padding to fit the final image inside this aspect ratio (for example 4:5 or 1.91:1)")
	fs.IntVar(&cfg.quality, "quality", defaultJPEGQuality, "JPEG quality (1-100)")
	fs.StringVar(&cfg.exifMake, "exif-make", "", "Override EXIF camera make")
	fs.StringVar(&cfg.exifModel, "exif-model", "", "Override EXIF camera model")
	fs.StringVar(&cfg.exifLensMake, "exif-lens-make", "", "Override EXIF lens make")
	fs.StringVar(&cfg.exifLensModel, "exif-lens-model", "", "Override EXIF lens model")
	fs.StringVar(&cfg.exifFocalLength, "exif-focal-length", "", "Override EXIF focal length in mm")
	fs.StringVar(&cfg.exifFocalLength35mm, "exif-focal-length-35mm", "", "Override EXIF 35mm-equivalent focal length in mm")
	fs.StringVar(&cfg.exifFNumber, "exif-f-number", "", "Override EXIF aperture, for example 1.4")
	fs.StringVar(&cfg.exifExposureTime, "exif-exposure-time", "", "Override EXIF exposure time, for example 1/125")
	fs.StringVar(&cfg.exifISO, "exif-iso", "", "Override EXIF ISO sensitivity")
	fs.StringVar(&cfg.exifDateTime, "exif-date-time-original", "", "Override EXIF date/time (YYYY:MM:DD HH:MM:SS)")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() != 0 {
		return Config{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	cfg.inputPaths = paths
	return cfg, nil
}

func printFlagGroup(fs *flag.FlagSet, output io.Writer, names ...string) {
	valueNames := map[string]string{
		"f": "path", "o": "path", "out-dir": "path", "pad-to": "ratio",
		"frame-ratio": "float", "quality": "int", "overlay-position": "position",
		"exif-make": "value", "exif-model": "value", "exif-lens-make": "value", "exif-lens-model": "value", "exif-focal-length": "mm", "exif-focal-length-35mm": "mm", "exif-f-number": "number", "exif-exposure-time": "rational", "exif-iso": "int", "exif-date-time-original": "datetime",
	}
	for _, name := range names {
		item := fs.Lookup(name)
		if item == nil {
			continue
		}
		if valueName := valueNames[name]; valueName != "" {
			fmt.Fprintf(output, "  -%s %s\n", name, valueName)
		} else {
			fmt.Fprintf(output, "  -%s\n", name)
		}
		description := item.Usage
		if item.DefValue != "" && item.DefValue != "false" && item.DefValue != "0" {
			description += fmt.Sprintf(" (default %s)", item.DefValue)
		}
		fmt.Fprintf(output, "        %s\n", description)
	}
}

func (cfg *Config) validate() error {
	if len(cfg.inputPaths) == 0 {
		return errors.New("provide at least one input path with -f")
	}
	if cfg.frameRatio < 0 || cfg.frameRatio > maxFrameRatio {
		return fmt.Errorf("-frame-ratio must be between 0 and %.2f", maxFrameRatio)
	}
	if cfg.quality < 1 || cfg.quality > 100 {
		return errors.New("-quality must be between 1 and 100")
	}
	if cfg.exifDateTime != "" {
		if _, err := time.Parse("2006:01:02 15:04:05", cfg.exifDateTime); err != nil {
			return fmt.Errorf("-exif-date-time-original must use YYYY:MM:DD HH:MM:SS")
		}
	}
	for flag, value := range map[string]string{"-exif-focal-length": cfg.exifFocalLength, "-exif-f-number": cfg.exifFNumber} {
		if value != "" {
			n, err := parseRational(value)
			if err != nil || n <= 0 || math.IsInf(n, 0) || math.IsNaN(n) {
				return fmt.Errorf("%s must be a positive number or rational", flag)
			}
		}
	}
	if cfg.exifExposureTime != "" {
		if _, err := formatExposureTime(cfg.exifExposureTime); err != nil {
			return fmt.Errorf("-exif-exposure-time: %w", err)
		}
	}
	if cfg.exifFocalLength35mm != "" {
		n, err := strconv.Atoi(cfg.exifFocalLength35mm)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("-exif-focal-length-35mm must be an integer from 1 to 65535")
		}
	}
	if cfg.exifISO != "" {
		n, err := strconv.Atoi(cfg.exifISO)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("-exif-iso must be an integer from 1 to 65535")
		}
	}
	if cfg.padTo != "" {
		parts := strings.Split(cfg.padTo, ":")
		if len(parts) != 2 {
			return fmt.Errorf("-pad-to must be a width:height ratio such as 4:5")
		}
		width, errWidth := strconv.ParseFloat(parts[0], 64)
		height, errHeight := strconv.ParseFloat(parts[1], 64)
		if errWidth != nil || errHeight != nil || width <= 0 || height <= 0 || math.IsNaN(width) || math.IsNaN(height) || math.IsInf(width, 0) || math.IsInf(height, 0) {
			return fmt.Errorf("-pad-to must contain positive width and height values, such as 4:5")
		}
		cfg.padRatio = width / height
	}
	switch cfg.overlayPosition {
	case overlayNone, overlayFullWidth, overlayTopLeft, overlayTopRight, overlayBottomLeft, overlayBottomRight:
	default:
		return fmt.Errorf("invalid -overlay-position %q", cfg.overlayPosition)
	}
	if cfg.outputPath != "" && len(cfg.inputPaths) != 1 {
		return errors.New("-o can only be used with one input; use -out-dir for multiple inputs")
	}
	for _, path := range cfg.inputPaths {
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("input file %q: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("input path %q must be a regular file", path)
		}
	}
	return nil
}

func (cfg Config) outputPaths() ([]string, error) {
	if cfg.outputPath != "" {
		return []string{cfg.outputPath}, nil
	}
	outputs := make([]string, len(cfg.inputPaths))
	seen := map[string]string{}
	for i, input := range cfg.inputPaths {
		name := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
		output := filepath.Join(cfg.outputDir, "exiframe-"+name+".jpg")
		key := canonicalPath(output)
		if previous, exists := seen[key]; exists {
			return nil, fmt.Errorf("inputs %q and %q would use the same output path %q", previous, input, output)
		}
		seen[key] = input
		outputs[i] = output
	}
	return outputs, nil
}

func samePath(first, second string) bool {
	if canonicalPath(first) == canonicalPath(second) {
		return true
	}
	firstInfo, err1 := os.Stat(first)
	secondInfo, err2 := os.Stat(second)
	return err1 == nil && err2 == nil && os.SameFile(firstInfo, secondInfo)
}

func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	resolvedDir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err == nil {
		return filepath.Join(resolvedDir, filepath.Base(abs))
	}
	return filepath.Clean(abs)
}

func run(args []string) error {
	cfg, err := parseConfig(args, os.Stderr)
	if err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	if cfg.outputPath == "" {
		if err := os.MkdirAll(cfg.outputDir, 0o755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
	}
	outputs, err := cfg.outputPaths()
	if err != nil {
		return err
	}
	for i := range cfg.inputPaths {
		for _, otherInput := range cfg.inputPaths {
			if samePath(outputs[i], otherInput) {
				return fmt.Errorf("output %q would overwrite input %q", outputs[i], otherInput)
			}
		}
	}
	var failures []error
	for i, input := range cfg.inputPaths {
		if err := processInput(cfg, input, outputs[i]); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", input, err))
			fmt.Fprintf(os.Stderr, "error: %v\n", failures[len(failures)-1])
			continue
		}
		fmt.Fprintf(os.Stderr, "created %s\n", outputs[i])
	}
	return errors.Join(failures...)
}

func processInput(cfg Config, inputPath, outputPath string) error {
	meta, warnings, err := getExif(inputPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v; continuing without EXIF data\n", err)
	} else {
		for _, warning := range warnings {
			fmt.Fprintf(os.Stderr, "warning: %v\n", warning)
		}
	}
	var exifSegment []byte
	if cfg.preserveExif || hasExifOverrides(cfg) {
		exifSegment, err = extractExifSegment(inputPath)
		if errors.Is(err, errNoExifSegment) || (hasExifOverrides(cfg) && !cfg.preserveExif && errors.Is(err, errNotJPEG)) {
			if cfg.preserveExif {
				fmt.Fprintf(os.Stderr, "warning: %q has no JPEG EXIF segment; output will not contain EXIF metadata\n", inputPath)
			}
			err = nil
		}
		if err != nil {
			return err
		}
	}
	if hasExifOverrides(cfg) {
		applyExifOverrides(meta, cfg)
		exifSegment, err = buildExifSegment(exifSegment, cfg)
		if err != nil {
			return err
		}
	}
	iccProfile, err := extractICCProfile(inputPath)
	if err != nil {
		return fmt.Errorf("preserve ICC profile: %w", err)
	}
	return renderImage(cfg, inputPath, outputPath, meta, exifSegment, iccProfile)
}
