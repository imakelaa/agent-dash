// Package pipeline turns coding agent activity on disk into events for the
// dashboard. It finds the project's transcript directories (package
// resolver), watches them for changes (package fswatch), parses new
// transcript lines (package transcript) and persists the results (package
// store).
//
// Imports point one way: pipeline uses its sub-packages, never the reverse.
package pipeline
