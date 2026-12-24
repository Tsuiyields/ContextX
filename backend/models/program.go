// Package models holds the shared domain types for ContextX services.
package models

import (
	"time"
)

// Scopes captures where a program's menu command appears.
type Scopes struct {
	File       bool `json:"file"`
	Directory  bool `json:"directory"`
	Background bool `json:"background"`
}

// ProgramChild is one native submenu entry of a group program.
type ProgramChild struct {
	Name string `json:"name"`

	Executable string `json:"executable"` // exe path or shellex:// scheme
	Arguments  string `json:"arguments,omitempty"`
	IconPath   string `json:"iconPath,omitempty"`
}

// Program is one user-configured context-menu entry.
type Program struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Executable      string         `json:"executable"`
	Arguments       string         `json:"arguments"`
	WorkingDir      string         `json:"workingDirectory"`
	IconPath        string         `json:"iconPath"`
	Description     string         `json:"description"`
	Enabled         bool           `json:"enabled"`
	SlotID          int            `json:"slotId"`
	MultiFileMode   string         `json:"multiFileMode"` // all | first | disabled
	SortOrder       int            `json:"sortOrder"`
	Scopes          Scopes         `json:"scopes"`
	Extensions      []string       `json:"extensions"`
	IsGroup         bool           `json:"isGroup"`
	Children        []ProgramChild `json:"children"`
	CLSID           string         `json:"clsid"`
	PackageName     string         `json:"packageName"`
	PackageVersion  string         `json:"packageVersion"`
	ClassicVerb     string         `json:"classicVerb"`
	ClassicDisabled bool           `json:"classicDisabled"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
}

// ScopesHasNone reports whether all three scopes are unchecked.
func (s Scopes) ScopesHasNone() bool { return !s.File && !s.Directory && !s.Background }

// CreateProgramInput validates-and-creates; ID is assigned by the service.
// JSON tags pin the wire format the Wails binding and the frontend agree on.
type CreateProgramInput struct {
	Name            string         `json:"Name"`
	Executable      string         `json:"Executable"`
	Arguments       string         `json:"Arguments"`
	WorkingDir      string         `json:"WorkingDir"`
	IconPath        string         `json:"IconPath"`
	Description     string         `json:"Description"`
	MultiFileMode   string         `json:"MultiFileMode"`
	Scopes          Scopes         `json:"Scopes"`
	Extensions      []string       `json:"Extensions"`
	IsGroup         bool           `json:"IsGroup"`
	Children        []ProgramChild `json:"Children"`
	ClassicDisabled bool           `json:"-"`
}

// UpdateProgramInput carries optional changes; nil pointers mean "keep".
type UpdateProgramInput struct {
	Name            *string         `json:"Name"`
	Executable      *string         `json:"Executable"`
	Arguments       *string         `json:"Arguments"`
	WorkingDir      *string         `json:"WorkingDir"`
	IconPath        *string         `json:"IconPath"`
	Description     *string         `json:"Description"`
	Enabled         *bool           `json:"Enabled"`
	MultiFileMode   *string         `json:"MultiFileMode"`
	Scopes          *Scopes         `json:"Scopes"`
	Extensions      *[]string       `json:"Extensions"`
	IsGroup         *bool           `json:"IsGroup"`
	Children        *[]ProgramChild `json:"Children"`
	ClassicDisabled *bool           `json:"ClassicDisabled"`
}
