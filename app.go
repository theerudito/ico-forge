package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ico-forge/pe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct{ ctx context.Context }

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) PickExecutable() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Choose a Windows executable",
		Filters: []runtime.FileFilter{{DisplayName: "Windows executable (*.exe)", Pattern: "*.exe"}},
	})
	if err != nil || path == "" {
		return path, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".exe") {
		return "", fmt.Errorf("choose a .exe file")
	}
	if err := pe.ValidateExecutable(path); err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) PickIcon() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Choose an icon",
		Filters: []runtime.FileFilter{{DisplayName: "Windows icon (*.ico)", Pattern: "*.ico"}},
	})
	if err != nil || path == "" {
		return path, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".ico") {
		return "", fmt.Errorf("choose a .ico file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if _, err := pe.ParseIcon(data); err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) Save(source, icon string, fields map[string]string) (string, error) {
	return a.save(source, icon, fields)
}

func (a *App) ReadExecutableFields(path string) (map[string]string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".exe") {
		return nil, fmt.Errorf("choose a .exe file")
	}
	return pe.ReadVersionFields(path)
}

func (a *App) save(source, icon string, fields map[string]string) (string, error) {
	if !strings.EqualFold(filepath.Ext(source), ".exe") {
		return "", fmt.Errorf("choose a .exe file")
	}
	if !strings.EqualFold(filepath.Ext(icon), ".ico") {
		return "", fmt.Errorf("choose a .ico file")
	}
	if err := pe.ValidateExecutable(source); err != nil {
		return "", err
	}
	name := filepath.Base(source)
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save a new executable",
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "Windows executable (*.exe)", Pattern: "*.exe"}},
	})
	if err != nil || path == "" {
		return path, err
	}
	return saveSelected(source, icon, path, fields, func() (string, error) {
		return runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
			Type:          runtime.QuestionDialog,
			Title:         "Replace existing executable?",
			Message:       "The selected output already exists. Replace it?",
			DefaultButton: "No",
		})
	})
}

func saveSelected(source, icon, path string, fields map[string]string, confirm func() (string, error)) (string, error) {
	exists, err := pe.DestinationExists(source, path)
	if err != nil {
		return "", err
	}
	if exists {
		before, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		answer, err := confirm()
		if err != nil {
			return "", err
		}
		if answer != "Yes" {
			return "", nil
		}
		after, err := os.Lstat(path)
		if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
			return "", fmt.Errorf("output changed after confirmation; choose it again")
		}
		if err := pe.ReplaceCopy(source, icon, path, fields); err != nil {
			return "", err
		}
		return path, nil
	}
	if err := pe.ReplaceCopyNoOverwrite(source, icon, path, fields); err != nil {
		return "", err
	}
	return path, nil
}
