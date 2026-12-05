// Package store holds the dashboard's picture of agent activity.
//
// State is a reducer: it folds the collector's updates into one Agent
// record per agent, with every column the UI shows already computed. It is
// owned by a single goroutine and needs no locks. The UI never sees events
// or the live State, only read-only snapshots of it.
package store
