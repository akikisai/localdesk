package update

import "context"

const asset = "LocalDesk-windows.zip"

func targetOf(exe string) string { return exe }

func unpack(_ context.Context, zip, dir, _ string) (string, error) { return unpackExe(zip, dir) }
