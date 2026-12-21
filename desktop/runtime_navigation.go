package service

import "github.com/SivanCola/deepzora/internal/control"

func (a *App) preserveRuntimeForNavigation(ctrl control.SessionAPI) bool {
	return controllerHasActiveRuntimeWork(ctrl)
}
