// Package collector turns the project's transcript files into a live
// stream of events. It reads each transcript incrementally (only the bytes
// appended since the last read), parses complete lines with package
// transcript, and tags the results with the agent they came from.
package collector
