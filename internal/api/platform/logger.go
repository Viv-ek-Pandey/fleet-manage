package platform

import (
	"fmt"
	"io"
	"log/slog"
)

func NewJSONLogger(level string, output io.Writer) (*slog.Logger, error) {
	parsed, err := parseLogLevel(level)
	if err != nil {
		return nil, err
	}
	if output == nil {
		return nil, fmt.Errorf("logger output must not be nil")
	}

	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: parsed})), nil
}
