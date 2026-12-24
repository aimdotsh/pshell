//go:build !darwin || !cgo || vivahead

package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"pshell/internal/workbench"
)

func bindRDPCapsLock(*app.Config, *workbench.State, *gfx.Canvas) {}
