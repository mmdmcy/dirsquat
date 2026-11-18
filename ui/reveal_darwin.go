package ui

func reveal(path string) error { return start("open", "-R", path) }

func openURL(url string) error { return start("open", url) }
