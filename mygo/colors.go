package main

import "github.com/egoist/mygo/ui"

type palette struct {
	chrome     ui.LinearGradient
	background ui.Color
	sidebar    ui.Color
	surface    ui.Color
	panel      ui.Color
	ink        ui.Color
	secondary  ui.Color
	muted      ui.Color
	line       ui.Color
	border     ui.Color
	hover      ui.Color
	blue       ui.Color
	primary    ui.Color
	wash       ui.Color
	green      ui.Color
	fast       ui.Color
	orange     ui.Color
	red        ui.Color
	dangerWash ui.Color
	subtle     ui.Color
	hairline   ui.Color
	shadow     ui.Color
	cyan       ui.Color
	track      ui.Color
	bars       ui.Color
	title      ui.Color
	caption    ui.Color
}

var light = palette{
	chrome: ui.LinearGradient{Angle: 155, Stops: []ui.GradientStop{
		{Color: ui.Hex("#f1f4faad"), At: 0},
		{Color: ui.Hex("#e3ebf9cc"), At: 0.4},
		{Color: ui.Hex("#e7ecf8aa"), At: 0.7},
		{Color: ui.Hex("#f4f5f8a8"), At: 1},
	}},
	background: ui.Hex("#f7f8fb"),
	sidebar:    ui.Hex("#eaf0fae8"),
	surface:    ui.Hex("#ffffff"),
	panel:      ui.Hex("#293b5c10"),
	ink:        ui.Hex("#1c202a"),
	secondary:  ui.Hex("#474f60"),
	muted:      ui.Hex("#697182"),
	line:       ui.Hex("#2a3c5b18"),
	border:     ui.Hex("#1a29452a"),
	hover:      ui.Hex("#314d7210"),
	blue:       ui.Hex("#096cdc"),
	primary:    ui.Hex("#0874ea"),
	wash:       ui.Hex("#e0eeff"),
	green:      ui.Hex("#148657"),
	fast:       ui.Hex("#1baf72"),
	orange:     ui.Hex("#e89716"),
	red:        ui.Hex("#dc4844"),
	dangerWash: ui.Hex("#ffebe8"),
	subtle:     ui.Hex("#ffffffd9"),
	hairline:   ui.Hex("#1a29450e"),
	shadow:     ui.Hex("#01266109"),
	cyan:       ui.Hex("#0eb9a2"),
	track:      ui.Hex("#c6ccd5"),
	bars:       ui.Hex("#ccd4df"),
	title:      ui.Hex("#152748"),
	caption:    ui.Hex("#526887"),
}
var dark = palette{
	chrome: ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{
		{Color: ui.Hex("#313955ce"), At: 0},
		{Color: ui.Hex("#272e45bc"), At: 0.4},
		{Color: ui.Hex("#292f42cf"), At: 0.72},
		{Color: ui.Hex("#222737bd"), At: 1},
	}},
	background: ui.Hex("#181b22"),
	sidebar:    ui.Hex("#282f43ef"),
	surface:    ui.Hex("#242831"),
	panel:      ui.Hex("#c8dcff16"),
	ink:        ui.Hex("#f4f6fb"),
	secondary:  ui.Hex("#c8cfdd"),
	muted:      ui.Hex("#a7afc0"),
	line:       ui.Hex("#e1ecff18"),
	border:     ui.Hex("#d0e3ff30"),
	hover:      ui.Hex("#ffffff0f"),
	blue:       ui.Hex("#68b4ff"),
	primary:    ui.Hex("#1688fa"),
	wash:       ui.Hex("#233c5a"),
	green:      ui.Hex("#51d697"),
	fast:       ui.Hex("#48d69c"),
	orange:     ui.Hex("#f4b552"),
	red:        ui.Hex("#ff887f"),
	dangerWash: ui.Hex("#492624"),
	subtle:     ui.Hex("#a6c3ff2b"),
	hairline:   ui.Hex("#dde9ff0e"),
	shadow:     ui.Hex("#00000014"),
	cyan:       ui.Hex("#51d9cd"),
	track:      ui.Hex("#636777"),
	bars:       ui.Hex("#485368"),
	title:      ui.Hex("#f2f6ff"),
	caption:    ui.Hex("#c1cee7"),
}
