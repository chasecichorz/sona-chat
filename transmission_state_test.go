package main

import (
	"path/filepath"
	"testing"

	"git.stormux.org/storm/barnard/config"
)

func TestDisconnectClearPreservesRememberedTransmissionState(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	userConfig := config.NewConfig(&configPath)
	if err := userConfig.SetRememberTransmissionState(true, false); err != nil {
		t.Fatal(err)
	}
	b := &Barnard{UserConfig: userConfig}

	b.setTransmitting(true)
	b.clearTransmittingForDisconnect()

	if b.isTransmitting() {
		t.Fatal("disconnect did not clear live transmission state")
	}
	if !userConfig.GetTransmissionActive() {
		t.Fatal("disconnect cleared the remembered transmission state")
	}
	if !b.shouldStartTransmission() {
		t.Fatal("remembered active transmission was not selected for restoration")
	}
}

func TestRememberedTransmissionStateIsIgnoredWhenDisabled(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	userConfig := config.NewConfig(&configPath)
	if err := userConfig.SetTransmissionActive(true); err != nil {
		t.Fatal(err)
	}
	b := &Barnard{UserConfig: userConfig}

	if b.shouldStartTransmission() {
		t.Fatal("disabled transmission-state remembering selected transmission for restoration")
	}
}
