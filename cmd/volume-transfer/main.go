package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	sharedconfig "github.com/LiteyukiStudio/devops/internal/config"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/LiteyukiStudio/devops/internal/transferjob"
	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
)

const controlRecordPrefix = "LUNA_VOLUME_TRANSFER_RESULT "

type controlRecord struct {
	ErrorCode string             `json:"errorCode,omitempty"`
	Result    transferjob.Result `json:"result"`
}

func main() { os.Exit(runMain(os.Args[1:])) }

func runMain(arguments []string) int {
	ctx := context.Background()
	startupConfig, err := sharedconfig.LoadTelemetry()
	if err != nil {
		telemetry.LogError(ctx, "Volume transfer startup failed", "volume_transfer.startup.failed",
			"volume_transfer.startup", "config.invalid",
			telemetry.WrapError("config.invalid", "verify shared telemetry environment variables", "load telemetry configuration", err))
		return 2
	}
	runtime, err := telemetry.Setup(ctx, telemetry.ServiceConfig{
		ServiceName:        "luna-volume-transfer",
		Endpoint:           startupConfig.Endpoint,
		Headers:            startupConfig.Headers,
		ResourceAttributes: startupConfig.ResourceAttributes,
		LogFormat:          startupConfig.LogFormat,
		LogColor:           startupConfig.LogColor,
		LogLevel:           startupConfig.LogLevel,
		NoColor:            startupConfig.NoColor,
	})
	if err != nil {
		telemetry.LogError(ctx, "Volume transfer startup failed", "volume_transfer.startup.failed",
			"volume_transfer.startup", "telemetry.initialization.failed",
			telemetry.WrapError("telemetry.initialization.failed", "verify the OTEL exporter configuration", "initialize telemetry", err))
		return 2
	}
	defer func() { _ = runtime.Shutdown(context.Background()) }()
	return run(arguments)
}

func run(arguments []string) int {
	if len(arguments) == 0 || len(arguments) == 1 && arguments[0] == "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		<-ctx.Done()
		return 0
	}
	switch arguments[0] {
	case "browse-serve":
		return runBrowseServe(arguments[1:])
	case "browse":
		return runBrowse(arguments[1:], os.Stdout)
	case "preview":
		return runPreview(arguments[1:], os.Stdout)
	case "download":
		return runDownload(arguments[1:], os.Stdout, os.Stderr)
	}
	if len(arguments) != 1 || arguments[0] != "import" && arguments[0] != "export" {
		telemetry.LogError(context.Background(), "Volume transfer rejected", "volume_transfer.rejected",
			"volume_transfer.validate", transferjob.CodeFormatUnsupported, errors.New("expected import or export command"))
		writeControlRecord(controlRecord{ErrorCode: transferjob.CodeFormatUnsupported})
		return 2
	}
	config, err := transferjob.ConfigFromEnv()
	if err != nil || config.Direction != arguments[0] {
		code := transferjob.CodeJobFailed
		if err != nil {
			code = transferjob.ErrorCode(err)
		} else {
			err = fmt.Errorf("configured direction %q does not match command %q", config.Direction, arguments[0])
		}
		telemetry.LogError(context.Background(), "Volume transfer startup failed", "volume_transfer.startup.failed",
			"volume_transfer.startup", "config.invalid",
			telemetry.WrapError("config.invalid", "verify the volume transfer job environment", "load volume transfer configuration", err))
		writeControlRecord(controlRecord{ErrorCode: code})
		return 2
	}
	ctx, err := transferjob.ContextWithRemoteTrace(context.Background(), config.Traceparent, config.Tracestate)
	if err != nil {
		telemetry.LogError(context.Background(), "Volume transfer startup failed", "volume_transfer.startup.failed",
			"volume_transfer.startup", "config.invalid",
			telemetry.WrapError("config.invalid", "verify traceparent and tracestate", "load remote trace context", err))
		writeControlRecord(controlRecord{ErrorCode: transferjob.ErrorCode(err)})
		return 2
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	runner, err := transferjob.NewRunner(config)
	if err != nil {
		telemetry.LogError(ctx, "Volume transfer startup failed", "volume_transfer.startup.failed",
			"volume_transfer.startup", "config.invalid",
			telemetry.WrapError("config.invalid", "verify the volume transfer runtime configuration", "create volume transfer runner", err))
		writeControlRecord(controlRecord{ErrorCode: transferjob.ErrorCode(err)})
		return 2
	}
	var source *os.File
	var destination *os.File
	if config.Direction == transferjob.DirectionImport {
		source = os.Stdin
	} else {
		destination = os.Stdout
	}
	result, err := runner.RunStream(ctx, source, destination)
	if err != nil {
		telemetry.LogError(ctx, "Volume transfer failed", "volume_transfer.failed",
			"volume_transfer.run", transferjob.ErrorCode(err), err)
		writeControlRecord(controlRecord{ErrorCode: transferjob.ErrorCode(err)})
		return 1
	}
	writeControlRecord(controlRecord{Result: result})
	return 0
}

func writeControlRecord(record controlRecord) {
	payload, err := json.Marshal(record)
	if err != nil {
		payload = []byte(`{"errorCode":"volume_transfer.job_failed"}`)
	}
	_, _ = fmt.Fprintf(os.Stderr, "%s%s\n", controlRecordPrefix, payload)
}

func runBrowseServe(args []string) int {
	fs := flag.NewFlagSet("browse-serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	idleTimeout := fs.Duration("idle-timeout", volumebrowse.DefaultIdleTimeout, "idle exit timeout")
	heartbeatPath := fs.String("heartbeat-path", volumebrowse.DefaultHeartbeatPath, "heartbeat file path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	timeout := *idleTimeout
	if timeout < volumebrowse.MinIdleTimeout {
		timeout = volumebrowse.MinIdleTimeout
	}
	if timeout > volumebrowse.MaxIdleTimeout {
		timeout = volumebrowse.MaxIdleTimeout
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	_ = volumebrowse.ServeIdle(ctx, *heartbeatPath, timeout, volumebrowse.DefaultIdlePollInterval)
	return 0
}

func runBrowse(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("browse", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataPath := fs.String("data-path", defaultBrowseDataPath(), "volume mount root")
	targetPath := fs.String("path", "/", "directory path relative to volume root")
	limit := fs.Int("limit", volumebrowse.DefaultBrowseLimit, "max entries")
	heartbeatPath := fs.String("heartbeat-path", defaultBrowseHeartbeatPath(), "heartbeat file path")
	traceparent := fs.String("traceparent", "", "W3C traceparent")
	tracestate := fs.String("tracestate", "", "W3C tracestate")
	if err := fs.Parse(args); err != nil {
		writeBrowseControlRecord(stdout, volumebrowse.ControlRecord{ErrorCode: volumebrowse.CodePathInvalid})
		return 2
	}
	ctx := browseContext(*traceparent, *tracestate)
	_ = volumebrowse.TouchHeartbeat(*heartbeatPath)
	result, err := volumebrowse.Browse(*dataPath, *targetPath, *limit)
	if err != nil {
		code := browseErrorCode(err)
		telemetry.LogError(ctx, "Volume browse failed", "volume_browse.failed", "volume_browse.list", code, errors.New(code))
		writeBrowseControlRecord(stdout, volumebrowse.ControlRecord{ErrorCode: code})
		return 1
	}
	writeBrowseControlRecord(stdout, volumebrowse.ControlRecord{Browse: &result})
	return 0
}

func runPreview(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataPath := fs.String("data-path", defaultBrowseDataPath(), "volume mount root")
	targetPath := fs.String("path", "", "file path relative to volume root")
	maxBytes := fs.Int64("max-bytes", volumebrowse.DefaultPreviewMaxBytes, "max preview bytes")
	heartbeatPath := fs.String("heartbeat-path", defaultBrowseHeartbeatPath(), "heartbeat file path")
	traceparent := fs.String("traceparent", "", "W3C traceparent")
	tracestate := fs.String("tracestate", "", "W3C tracestate")
	if err := fs.Parse(args); err != nil {
		writeBrowseControlRecord(stdout, volumebrowse.ControlRecord{ErrorCode: volumebrowse.CodePathInvalid})
		return 2
	}
	ctx := browseContext(*traceparent, *tracestate)
	_ = volumebrowse.TouchHeartbeat(*heartbeatPath)
	result, err := volumebrowse.Preview(*dataPath, *targetPath, *maxBytes)
	if err != nil {
		code := browseErrorCode(err)
		telemetry.LogError(ctx, "Volume preview failed", "volume_browse.failed", "volume_browse.preview", code, errors.New(code))
		writeBrowseControlRecord(stdout, volumebrowse.ControlRecord{ErrorCode: code})
		return 1
	}
	writeBrowseControlRecord(stdout, volumebrowse.ControlRecord{Preview: &result})
	return 0
}

func runDownload(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataPath := fs.String("data-path", defaultBrowseDataPath(), "volume mount root")
	targetPath := fs.String("path", "", "file path relative to volume root")
	maxBytes := fs.Int64("max-bytes", volumebrowse.DefaultDownloadMaxBytes, "max download bytes")
	heartbeatPath := fs.String("heartbeat-path", defaultBrowseHeartbeatPath(), "heartbeat file path")
	traceparent := fs.String("traceparent", "", "W3C traceparent")
	tracestate := fs.String("tracestate", "", "W3C tracestate")
	if err := fs.Parse(args); err != nil {
		writeBrowseControlRecord(stderr, volumebrowse.ControlRecord{ErrorCode: volumebrowse.CodePathInvalid})
		return 2
	}
	ctx := browseContext(*traceparent, *tracestate)
	_ = volumebrowse.TouchHeartbeat(*heartbeatPath)
	result, err := volumebrowse.Download(*dataPath, *targetPath, stdout, *maxBytes)
	if err != nil {
		code := browseErrorCode(err)
		telemetry.LogError(ctx, "Volume download failed", "volume_browse.failed", "volume_browse.download", code, errors.New(code))
		writeBrowseControlRecord(stderr, volumebrowse.ControlRecord{ErrorCode: code})
		return 1
	}
	writeBrowseControlRecord(stderr, volumebrowse.ControlRecord{Download: &result})
	return 0
}

func defaultBrowseDataPath() string {
	return "/volume"
}

func defaultBrowseHeartbeatPath() string {
	return volumebrowse.DefaultHeartbeatPath
}

func browseContext(traceparent, tracestate string) context.Context {
	if strings.TrimSpace(traceparent) == "" {
		return context.Background()
	}
	ctx, err := transferjob.ContextWithRemoteTrace(context.Background(), traceparent, tracestate)
	if err != nil {
		return context.Background()
	}
	return ctx
}

func browseErrorCode(err error) string {
	if code := volumebrowse.ErrorCode(err); code != "" {
		return code
	}
	return volumebrowse.CodeFailed
}

func writeBrowseControlRecord(w io.Writer, record volumebrowse.ControlRecord) {
	payload, err := json.Marshal(record)
	if err != nil {
		payload = []byte(`{"errorCode":"volume_browse.failed"}`)
	}
	_, _ = fmt.Fprintf(w, "%s%s\n", volumebrowse.ControlRecordPrefix, payload)
}
