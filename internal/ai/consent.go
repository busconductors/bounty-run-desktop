package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Reasons Authorize refuses a call.
var (
	ErrDisabled       = errors.New("ai: AI features are turned off in Settings")
	ErrNoConsent      = errors.New("ai: AI is not allowed on this run")
	ErrBodiesDisabled = errors.New("ai: sending request and response bodies is turned off in Settings")
	ErrUnredacted     = errors.New("ai: this run kept unredacted evidence, so bodies are never sent")
)

// Policy is the part of the settings that Authorize needs.
type Policy struct {
	Enabled    bool
	SendBodies bool
}

type consentDoc struct {
	V     int  `json:"v"`
	Allow bool `json:"allow"`
}

func consentPath(runDir string) string {
	return filepath.Join(runDir, sidecarDir, consentName+".json")
}

// ReadConsent reports whether the user allowed AI on this run. It is false
// when never set, and false with an error when the record is unreadable.
func ReadConsent(runDir string) (bool, error) {
	b, err := os.ReadFile(consentPath(runDir))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("ai: read consent: %w", err)
	}
	var doc consentDoc
	if err := json.Unmarshal(b, &doc); err != nil || doc.V != sidecarVersion {
		return false, errors.New("ai: the consent record of this run is not readable")
	}
	return doc.Allow, nil
}

// WriteConsent records the user's choice for one run.
func WriteConsent(runDir string, allow bool) error {
	return writeJSON(consentPath(runDir), consentDoc{V: sidecarVersion, Allow: allow})
}

// UnredactedEvidence reports whether the run's evidence may hold secrets. Only
// a run.json that records redaction counts as redacted.
func UnredactedEvidence(runDir string) bool {
	b, err := os.ReadFile(filepath.Join(runDir, "run.json"))
	if err != nil {
		return true
	}
	var info struct {
		Flags struct {
			Unredacted *bool `json:"evidence_unredacted"`
		} `json:"flags"`
	}
	if err := json.Unmarshal(b, &info); err != nil || info.Flags.Unredacted == nil {
		return true
	}
	return *info.Flags.Unredacted
}

// Authorize is the check every AI action on a run makes before it builds a
// request. wantBodies is true when the request would carry evidence bodies.
func Authorize(runDir string, p Policy, wantBodies bool) error {
	if !p.Enabled {
		return ErrDisabled
	}
	allowed, err := ReadConsent(runDir)
	if err != nil {
		return err
	}
	switch {
	case !allowed:
		return ErrNoConsent
	case !wantBodies:
		return nil
	case !p.SendBodies:
		return ErrBodiesDisabled
	case UnredactedEvidence(runDir):
		return ErrUnredacted
	}
	return nil
}
