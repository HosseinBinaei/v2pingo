//go:build tools

package mobile

// gomobile bind runs gobind inside this module and needs the bind package to
// resolve; the tools build tag keeps it out of the library itself.
import _ "github.com/sagernet/gomobile/bind"
