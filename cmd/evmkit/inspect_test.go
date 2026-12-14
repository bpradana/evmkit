package main

import (
	"strings"
	"testing"
)

func TestDoctorRejectsUnsupportedEndpointAndFlags(t *testing.T) {
	for _, args := range [][]string{{
		"--timeout",
		"invalid",
		"http://mock.invalid",
	}, {
		"htp://mock.invalid",
	}} {
		if err := run(t.Context(), append([]string{"doctor"}, args...)); err == nil {
			t.Errorf("doctor(%v) succeeded", args)
		}
	}
}

func TestInspectTxValidatesHashBeforeNetworking(t *testing.T) {
	for _, hash := range []string{"0x1", strings.Repeat("b", 64), "nope"} {
		err := run(t.Context(), []string{"tx", "--rpc", "http://mock.invalid", hash})
		if err == nil || !strings.Contains(err.Error(), "32-byte") {
			t.Errorf("inspectTx(%q) = %v", hash, err)
		}
	}
}
