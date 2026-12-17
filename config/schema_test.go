package config

import (
	"encoding/json"
	"testing"
)

func TestSchemaDescribesVersionedProject(t *testing.T) {
	var schema struct {
		Title      string `json:"title"`
		Properties map[string]struct {
			Constant int `json:"const"`
		} `json:"properties"`
	}

	if err := json.Unmarshal([]byte(Schema), &schema); err != nil {
		t.Fatal(err)
	}

	if schema.Title == "" || schema.Properties["version"].Constant != 1 {
		t.Fatalf("invalid project schema: %+v", schema)
	}
}
