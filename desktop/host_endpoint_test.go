package service

import "testing"

func TestStartUpdateEndpointNoopWithoutHostRPC(t *testing.T) {
	release, err := startUpdateEndpoint()
	if err != nil {
		t.Fatalf("startUpdateEndpoint: %v", err)
	}
	if release == nil {
		t.Fatal("startUpdateEndpoint returned a nil release function")
	}
	release()
}
