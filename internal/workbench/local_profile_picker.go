// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"pshell/internal/buildinfo"
	"pshell/internal/i18n"
)

const localProfilePickerRoot = "local-profile-picker"

// OpenLocalProfilePicker lists configurations without loading their workbenches.
// open starts the selected workbench. Its app lock gates access to the profile.
func OpenLocalProfilePicker(application *app.Application, base string, languages []string, open func(LocalProfile) error) error {
	profiles, err := localProfiles(base)
	look := appearanceDark
	if app.SystemAppearance() == app.AppearanceLight {
		look = appearanceLight
	}
	picker := newLocalProfilePicker(base, languages, look, profiles, err)
	picker.application = application
	picker.open = open
	var canvas gfx.Canvas
	window, err := application.OpenWindow(picker.config(), &canvas)
	if err != nil {
		return err
	}
	picker.window = window
	return nil
}

type localProfilePicker struct {
	invalidator                            app.Invalidator
	application                            *app.Application
	window                                 *app.Window
	base                                   string
	profiles                               []LocalProfile
	messages                               i18n.Messages
	page                                   *ui.Page
	palette                                *palette
	open                                   func(LocalProfile) error
	creating                               bool
	busy                                   bool
	problem                                string
	notice                                 string
	name, password, confirm                text.Editor
	nameField, passwordField, confirmField ui.Field
}

func newLocalProfilePicker(base string, languages []string, look appearance, profiles []LocalProfile, loadErr error) *localProfilePicker {
	p := &localProfilePicker{base: base, profiles: profiles, messages: i18n.For(languageForTags(languages)), palette: look.palette()}
	if loadErr != nil {
		p.problem = p.messages.Profiles.CannotRead
	}
	p.nameField.Bind(&p.name)
	p.passwordField.Bind(&p.password)
	p.confirmField.Bind(&p.confirm)
	p.passwordField.Secure, p.confirmField.Secure = true, true
	theme := p.palette.theme()
	p.page = ui.NewPage(ui.PageConfig{Tree: &tree, Root: localProfilePickerRoot, Theme: &theme, View: p.declare})
	return p
}

func (p *localProfilePicker) config() app.Config {
	return ui.Configure(p.page, app.Config{
		Title: buildinfo.ProductName, Icon: AppIcon(), Invalidator: &p.invalidator,
		Width: 620, Height: 600, MinWidth: 420, MinHeight: 470,
	})
}

func (p *localProfilePicker) declare(c ui.C) {
	m, lock := p.messages.Profiles, p.messages.AppLock
	width := min(float32(500), max(c.Bounds().Width-48, 0))
	ui.Scroll(c).Fill().Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Items(ui.Center).Background(p.palette.workspace).Children(func() {
			ui.Column(c).Width(width).PadSides(30, 0, 30, 0).Gap(13).Children(func() {
				ui.Text(c, buildinfo.ProductName).FontSize(16).Weight(gfx.WeightSemibold).Color(p.palette.muted)
				title := m.Title
				if p.creating {
					title = m.Create
				}
				ui.Text(c, title).FontSize(30).Weight(gfx.WeightSemibold).Color(p.palette.text)
				ui.Paragraph(c, m.Description, 0).FontSize(14).Color(p.palette.muted).LineHeight(21)
				if p.creating {
					ui.TextField(c, &p.nameField, m.Name, m.Name).FillWidth().Height(44).Disabled(p.busy)
					ui.TextField(c, &p.passwordField, lock.NewPassword, lock.NewPassword).FillWidth().Height(44).Disabled(p.busy)
					ui.TextField(c, &p.confirmField, lock.ConfirmPassword, lock.ConfirmPassword).
						FillWidth().Height(44).Disabled(p.busy).OnKey(p.submitKey)
					ui.Paragraph(c, lock.Minimum, 0).FontSize(13).Color(p.palette.muted).LineHeight(19)
					label := m.Create
					if p.busy {
						label = lock.Working
					}
					ui.Row(c).FillWidth().Gap(10).Children(func() {
						if ui.Button(c, lock.Cancel).Outline().Height(40).Disabled(p.busy).Clicked() {
							c.After(func() {
								p.resetForm()
								p.creating = false
							})
						}
						if ui.Button(c, label).Grow(1).Height(40).Disabled(p.busy).Clicked() {
							c.After(p.create)
						}
					})
				} else {
					for index, profile := range p.profiles {
						name := profile.Name
						if name == "" {
							name = m.Default
						}
						if ui.Button(c.KeyInt(index), name).FillWidth().Height(46).Outline().Clicked() {
							c.After(func() { p.pick(profile) })
						}
					}
					if ui.Button(c, m.Create).FillWidth().Height(42).Clicked() {
						c.After(func() {
							p.problem, p.notice = "", ""
							p.creating = true
						})
					}
				}
				if p.problem != "" {
					ui.Paragraph(c, p.problem, 0).FontSize(14).Color(p.palette.danger).LineHeight(21)
				}
				if p.notice != "" {
					ui.Paragraph(c, p.notice, 0).FontSize(14).Color(p.palette.text).LineHeight(21)
				}
			})
		})
	})
}

func (p *localProfilePicker) pick(profile LocalProfile) {
	if p.busy {
		return
	}
	if err := p.open(profile); err != nil {
		p.problem = fmt.Sprintf("%s %s", p.messages.Profiles.CannotOpen, err)
		p.invalidator.Invalidate()
		return
	}
	p.window.Close()
}

func (p *localProfilePicker) resetForm() {
	p.name, p.password, p.confirm = text.Editor{}, text.Editor{}, text.Editor{}
	p.problem = ""
}

func (p *localProfilePicker) submitKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Key != gfx.KeyEnter || event.Release || event.Repeat {
		return gfx.EventResult{}
	}
	p.create()
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (p *localProfilePicker) create() {
	if p.busy {
		return
	}
	m, lock := p.messages.Profiles, p.messages.AppLock
	name, password := strings.TrimSpace(p.name.String()), p.password.String()
	var problem string
	switch {
	case !validProfileName(name):
		problem = m.NameInvalid
	case strings.EqualFold(name, m.Default):
		problem = m.Duplicate
	case password == "":
		problem = lock.Required
	case password != p.confirm.String():
		problem = lock.Mismatch
	}
	if problem != "" {
		p.problem = problem
		p.invalidator.Invalidate()
		return
	}
	p.resetForm()
	p.busy = true
	p.invalidator.Invalidate()
	go func() {
		_, err := createLocalProfile(p.base, name, password)
		p.application.Post(func() {
			if p.window.Closed() {
				return
			}
			p.busy = false
			if err == nil {
				p.profiles, err = localProfiles(p.base)
				p.creating, p.notice = false, m.Created
				if err != nil {
					p.problem = m.CannotRead
				}
				p.invalidator.Invalidate()
				return
			}
			p.name.Insert(name)
			switch {
			case errors.Is(err, errProfileName):
				p.problem = m.NameInvalid
			case errors.Is(err, errProfileDuplicate):
				p.problem = m.Duplicate
			case errors.Is(err, errLockPasswordTooShort):
				p.problem = lock.Minimum
			case errors.Is(err, errLockPasswordTooLong):
				p.problem = lock.PasswordTooLong
			default:
				p.problem = m.CannotCreate
			}
			p.invalidator.Invalidate()
		})
	}()
}
