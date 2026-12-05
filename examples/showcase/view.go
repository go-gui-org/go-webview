package main

import (
	"github.com/go-gui-org/go-gui/gui"
)

// mainView is the go-gui window: open and close the web window, switch
// its page, its colour mode, send it a message, and read what it sent.
func mainView(w *gui.Window) gui.View {
	theme := gui.CurrentTheme()
	app := gui.State[App](w)
	open := app.Web != nil

	showing := "nothing yet"
	switch app.Page {
	case pageLanding:
		showing = "the landing page"
	case pagePortfolio:
		showing = "the portfolio"
	}

	inbox := make([]gui.View, 0, len(app.Inbox)+1)
	if len(app.Inbox) == 0 {
		inbox = append(inbox, gui.Text(gui.TextCfg{
			Text: "Nothing yet. Use the contact form on the landing page.", Mode: gui.TextModeWrap,
			TextStyle: theme.TextStyleSecondary,
		}))
	}
	for _, line := range app.Inbox {
		inbox = append(inbox, gui.Text(gui.TextCfg{Text: line, Mode: gui.TextModeWrap}))
	}

	return gui.Column(gui.ContainerCfg{
		Sizing:     gui.FillFill,
		Padding:    theme.PaddingLarge,
		Spacing:    gui.SpacingMedium,
		SizeBorder: gui.NoBorder,
		Content: []gui.View{
			gui.Text(gui.TextCfg{Text: "go-webview showcase", TextStyle: theme.TextStyleTitle}),
			gui.Text(gui.TextCfg{Text: app.Status, TextStyle: theme.TextStyleSecondary}),
			row(
				button("open", "Open web window", gui.ButtonPrimary, open, openWeb),
				button("close", "Close it", gui.ButtonSecondary, !open, func(w *gui.Window) {
					gui.State[App](w).Web.Close()
				}),
			),
			gui.Separator(gui.SeparatorCfg{}),

			gui.Text(gui.TextCfg{Text: "Page", TextStyle: theme.TextStyleTitleSmall}),
			row(
				pageButton(app, pageLanding, "Landing"),
				pageButton(app, pagePortfolio, "Portfolio"),
			),
			gui.Text(gui.TextCfg{Text: "Showing: " + showing, TextStyle: theme.TextStyleSecondary}),
			gui.Switch(gui.SwitchCfg{
				ID:       "dark",
				Label:    "Dark page",
				Selected: app.DarkPage,
				OnClick: func(ctx gui.EventCtx) {
					setDarkPage(ctx.Window, !gui.State[App](ctx.Window).DarkPage)
					ctx.Consume()
				},
			}),
			gui.Separator(gui.SeparatorCfg{}),

			gui.Text(gui.TextCfg{Text: "Message to the page", TextStyle: theme.TextStyleTitleSmall}),
			gui.Input(gui.InputCfg{
				ID:          "draft",
				Text:        app.Draft,
				Placeholder: "Shown as a toast on the page",
				Sizing:      gui.FillFit,
				OnTextChanged: func(s string, ctx gui.EventCtx) {
					gui.State[App](ctx.Window).Draft = s
					ctx.Consume()
				},
			}),
			button("send", "Send toast", gui.ButtonSecondary, !open, sendToast),
			gui.Separator(gui.SeparatorCfg{}),

			gui.Text(gui.TextCfg{Text: "From the page", TextStyle: theme.TextStyleTitleSmall}),
			gui.Column(gui.ContainerCfg{
				Sizing:     gui.FillFit,
				Padding:    gui.PaddingNone,
				Spacing:    gui.SpacingSmall,
				SizeBorder: gui.NoBorder,
				Content:    inbox,
			}),
		},
	})
}

// pageButton switches the web window to page. The page it shows now is
// the primary button.
func pageButton(app *App, page, label string) gui.View {
	variant := gui.ButtonSecondary
	if app.Page == page {
		variant = gui.ButtonPrimary
	}
	return button("page-"+page, label, variant, app.Web == nil, func(w *gui.Window) {
		navigate(w, page)
	})
}

func button(id, label string, variant gui.ButtonVariant, disabled bool, do func(*gui.Window)) gui.View {
	return gui.Button(gui.ButtonCfg{
		ID:       id,
		Variant:  variant,
		Disabled: disabled,
		Content:  []gui.View{gui.Text(gui.TextCfg{Text: label})},
		OnClick: func(ctx gui.EventCtx) {
			do(ctx.Window)
			ctx.Consume()
		},
	})
}

func row(content ...gui.View) gui.View {
	return gui.Row(gui.ContainerCfg{
		Sizing:     gui.FillFit,
		Padding:    gui.PaddingNone,
		Spacing:    gui.SpacingSmall,
		SizeBorder: gui.NoBorder,
		Content:    content,
	})
}
