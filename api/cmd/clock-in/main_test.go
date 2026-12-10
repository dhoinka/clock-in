package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestLoggerUsesCloudLoggingMessageField(t *testing.T) {
	var output bytes.Buffer
	newLogger(&output).Info("API listening", "address", ":8080")

	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["message"] != "API listening" || entry["address"] != ":8080" {
		t.Fatalf("unexpected log entry: %s", output.String())
	}
	if _, ok := entry["msg"]; ok {
		t.Fatalf("unexpected msg field: %s", output.String())
	}
}
