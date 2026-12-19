//go:build windows

package service

import "testing"

func TestStartUpdateEndpointWithoutHostRPCIsNoop(t *testing.T) {
	release, err := startUpdateEndpoint()
	if err != nil {
		t.Fatalf("startUpdateEndpoint: %v", err)
	}
	if release == nil {
		t.Fatal("startUpdateEndpoint returned a nil release function")
	}
	release()
}
