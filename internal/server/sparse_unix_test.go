//go:build unix

package server

import "os"

func sparse(*os.File) {} // they all are
