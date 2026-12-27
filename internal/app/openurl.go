package app

import "github.com/egoist/mygo"

func openURLDefault(url string) error { return mygo.Shell.OpenExternal(url) }
