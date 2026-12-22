package core

import "errors"

// LinkChildCommand is the hidden first argument that turns this binary into the link role's launcher.
const LinkChildCommand = "link-child"

// linkCageExit is the launcher's exit code when it could not restrict itself.
const linkCageExit = 97

// errLinkIsolation means the link role cannot be kept away from the server's files, so it is not started.
var errLinkIsolation = errors.New("link role cannot be isolated")

// ref: c27156969f74
