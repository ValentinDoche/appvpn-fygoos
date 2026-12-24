package appvpn

// Reader of .ovpn files.
//
// It guarantees that nothing of the file reaches the OpenVPN client as text.
// Each line is used (read into a typed value, checked), dropped (it changes
// nothing once App VPN writes the configuration) or refuses the file; an unknown
// one refuses it. Certificates and keys are decoded and encoded again. No path of
// the file is ever opened, and no error quotes a value of the file, but for the
// name of a certificate or key file that is missing.

import (
	"crypto"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxOpenVPNFile    = 64 << 10 // an ExpressVPN file has 8.5 KB
	maxOpenVPNLine    = 4 << 10  // a key may be on a single line
	maxOpenVPNRemotes = 64       // the client's own limit
	maxOpenVPNWords   = 16       // the same
	maxOpenVPNWord    = 255      // the same
	maxAuthorities    = 10
	maxChain          = 5
	maxDER            = 8 << 10 // one certificate or key
	// maxVerifyName leaves room for the rest of the line, 255 characters in all.
	maxVerifyName = 200

	defaultOpenVPNPort = 1194
	protoUDP           = "udp"
	protoTCP           = "tcp"
)

// openVPNConf is what App VPN keeps of a .ovpn file. Every string is one of our
// own, or was checked against a set of characters without quote nor line break.
type openVPNConf struct {
	remotes    []openVPNRemote // at least one
	random     bool            // remote-random: to shuffle before use
	needsLogin bool

	ca, cert, key string // PEM; cert and key are both there or both empty
	// One of the three at most. tlsAuth and tlsCrypt are static keys.
	tlsAuth, tlsCrypt, tlsCryptV2 string
	keyDirection                  string // "", "0" or "1"

	tlsVersion, tlsProfile string // tls-version-min and tls-cert-profile, "" is the client's default

	auth     string   // "" is the client's default
	ciphers  []string // of the file, in its order
	fallback string   // for a server that does not negotiate

	verifyName, verifyType string // type: name, name-prefix or subject
	remoteCertTLS          bool

	fragment, mssfix, tunMTU, renegSec string // the parameters, "" when not set
	compression                        string // the whole line, "" when not set
}

// openVPNRemote is a server of the file: a name or an IPv4 address. A name still
// has to be resolved, and its address checked.
type openVPNRemote struct {
	host  string
	port  uint16
	proto string // protoUDP or protoTCP
}

// ErrInvalidOpenVPN is the class of the files that can't be used.
var ErrInvalidOpenVPN = errors.New("invalid OpenVPN configuration")

// openVPNFileError is a fileError (code and sentence for the window) that is
// ErrInvalidOpenVPN and not ErrInvalidWireGuard.
type openVPNFileError struct{ file fileError }

func (e *openVPNFileError) Error() string { return e.file.reason + ": " + ErrInvalidOpenVPN.Error() }
func (e *openVPNFileError) Unwrap() error { return ErrInvalidOpenVPN }

// As gives the fileError to those who look for one.
func (e *openVPNFileError) As(target any) bool {
	t, ok := target.(**fileError)
	if ok {
		*t = &e.file
	}
	return ok
}

func newOpenVPNError(code, reason, text string) *openVPNFileError {
	return &openVPNFileError{fileError{code, reason, text}}
}

const textDownloadAgain = " Download it again from your provider."

var (
	errOpenVPNTooLarge   = newOpenVPNError(codeFileTooLarge, "too large", "This file is too large for an OpenVPN file. Choose another one.")
	errNotOpenVPN        = newOpenVPNError(codeInvalidFile, "not an OpenVPN file", "This is not an OpenVPN file. Choose a .ovpn file from your provider.")
	errOpenVPNLine       = newOpenVPNError(codeInvalidFile, "unreadable line", "A line of this file can't be read."+textDownloadAgain)
	errOpenVPNUnknown    = newOpenVPNError(codeInvalidFile, "unknown option", "This file has an option that App VPN does not know. Ask your provider for a standard OpenVPN file.")
	errOpenVPNNoRemote   = newOpenVPNError(codeFileNoEndpoint, "no remote", "This file has no server address."+textDownloadAgain)
	errOpenVPNBadRemote  = newOpenVPNError(codeInvalidFile, "unusable remote", "A server address in this file is not valid."+textDownloadAgain)
	errOpenVPNManyRemote = newOpenVPNError(codeInvalidFile, "too many remotes", "This file has too many servers. Use a file with fewer servers.")
	errOpenVPNIPv6       = newOpenVPNError(codeInvalidFile, "remotes in IPv6", "The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4.")
	errOpenVPNTap        = newOpenVPNError(codeInvalidFile, "not a tun device", "This file uses the TAP mode, which App VPN can't use. Ask your provider for a file with the TUN mode.")
	errOpenVPNNoCA       = newOpenVPNError(codeInvalidFile, "no ca", "This file has no certificate to check the server."+textDownloadAgain)
	errOpenVPNBadCert    = newOpenVPNError(codeInvalidFile, "unusable certificate", "A certificate in this file is not valid."+textDownloadAgain)
	errOpenVPNExpired    = newOpenVPNError(codeInvalidFile, "expired ca", "The certificate of this file has expired."+textDownloadAgain)
	errOpenVPNBadKey     = newOpenVPNError(codeInvalidFile, "unusable key", "A key in this file is not valid."+textDownloadAgain)
	errOpenVPNEncrypted  = newOpenVPNError(codeInvalidFile, "encrypted key", "The key of this file is protected by a password, which App VPN can't use. Ask your provider for a file without it.")
	errOpenVPNNoLogin    = newOpenVPNError(codeInvalidFile, "neither login nor certificate", "This file has no way to sign in to the server."+textDownloadAgain)
	errOpenVPNTwoTLSKeys = newOpenVPNError(codeInvalidFile, "several tls keys", "This file has several keys where one is allowed."+textDownloadAgain)
	errOpenVPNCipher     = newOpenVPNError(codeInvalidFile, "no usable cipher", "This file uses an encryption that is missing or too old. Ask your provider for a file with AES or ChaCha20.")
	errOpenVPNAuth       = newOpenVPNError(codeInvalidFile, "unusable auth", "This file uses a message check that is missing or too old. Ask your provider for a file with SHA256 or SHA512.")
	errOpenVPNCompressed = newOpenVPNError(codeInvalidFile, "compression", "This file uses compression, which App VPN refuses. Ask your provider for a file without it.")
)

// refusal is why an option refuses the file. The sentence takes its name.
type refusal struct{ reason, text string }

var (
	refusedScript  = refusal{"runs a program", `This file asks to run a program ("%s"), which App VPN never does. Use a file without this option.`}
	refusedFile    = refusal{"uses something else of the computer", `This file uses something outside of itself ("%s"), which App VPN can't use. Use a file without this option.`}
	refusedControl = refusal{"controls the client", `This file changes how OpenVPN is run ("%s"), which only App VPN does. Use a file without this option.`}
	refusedNetwork = refusal{"unsupported mode", `This file uses a mode that App VPN does not support ("%s"). Ask your provider for a standard OpenVPN file.`}
	refusedServer  = refusal{"for a server", `This file is for a server ("%s"). Choose the one for a client.`}
	refusedValue   = refusal{"unusable value", `The option "%s" of this file is not valid.` + textDownloadAgain}
)

// of names the option, always one of our own lists.
func (r refusal) of(option string) error {
	return newOpenVPNError(codeInvalidFile, r.reason+" ("+option+")", fmt.Sprintf(r.text, option))
}

// openVPNRefused has the known options that refuse a file.
var openVPNRefused = optionGroups(map[refusal]string{
	refusedScript: `up down route-up route-pre-down ipchange tls-verify auth-user-pass-verify learn-address client-connect
		client-disconnect client-crresponse tls-crypt-v2-verify tls-export-cert dns-updown`,
	refusedFile: `plugin providers engine pkcs11-providers pkcs11-id pkcs11-id-management pkcs11-pin-cache pkcs11-cert-private
		pkcs11-private-mode pkcs11-protected-authentication cryptoapicert config cd chroot tmp-dir iproute dev-node capath
		crl-verify replay-persist http-proxy-user-pass pkcs12 askpass extra-certs win-sys`,
	refusedControl: `management management-client management-client-auth management-client-group management-client-user
		management-external-cert management-external-key management-forget-disconnect management-hold management-log-cache
		management-query-passwords management-query-proxy management-query-remote management-signal management-up-down
		mark bind-dev local service setcon vrf mktun rmtun`,
	refusedNetwork: `lladdr client-nat http-proxy http-proxy-option http-proxy-override http-proxy-retry http-proxy-timeout socks-proxy
		socks-proxy-retry secret ifconfig ifconfig-ipv6 static-challenge connection peer-fingerprint verify-hash no-replay
		keying-material-exporter gremlin shaper multihome passtos`,
	refusedServer: `tls-server mode server server-ipv6 server-bridge port-share dh push client-to-client client-config-dir
		ifconfig-pool ifconfig-pool-persist ifconfig-push max-clients duplicate-cn username-as-common-name verify-client-cert
		client-cert-not-required auth-gen-token iroute`,
})

// openVPNDropped has the options that change nothing: App VPN routes, sets the
// DNS and starts the client again by itself, and writes its own timeouts. The
// client's own list of TLS ciphers is at least as strong as those of the files.
var openVPNDropped = strings.Fields(`route route-ipv6 route-gateway route-metric route-delay route-method route-nopull route-noexec
	redirect-gateway redirect-private block-ipv6 dhcp-option dns block-outside-dns register-dns ip-win32 windows-driver
	ifconfig-nowarn ifconfig-noexec topology tun-ipv6 pull-filter allow-pull-fqdn persist-key persist-tun persist-remote-ip
	persist-local-ip resolv-retry connect-retry connect-retry-max connect-timeout server-poll-timeout hand-window tran-window
	tls-timeout ping ping-restart ping-exit ping-timer-rem keepalive inactive explicit-exit-notify float fast-io sndbuf rcvbuf
	socket-flags txqueuelen tun-mtu-extra tun-mtu-max link-mtu udp-mtu mtu-disc mtu-test verb mute mute-replay-warnings
	replay-window auth-nocache auth-retry keysize ncp-disable compat-mode comp-noadapt allow-compression remote-random-hostname
	push-peer-info script-security setenv setenv-safe ignore-unknown-option user group nice mlock daemon
	tls-version-max tls-cipher tls-ciphersuites tls-groups ecdh-curve log log-append status status-version syslog
	writepid suppress-timestamps machine-readable-output errors-to-stderr disable-occ disable-dco opt-verify lport bind up-restart
	down-pre up-delay remap-usr1`)

// resolverScripts only set the DNS, which App VPN does itself.
var resolverScripts = []string{"update-resolv-conf", "update-systemd-resolved", "client.up", "client.down"}

func optionGroups(groups map[refusal]string) map[string]refusal {
	res := map[string]refusal{}
	for r, names := range groups {
		for _, name := range strings.Fields(names) {
			res[name] = r
		}
	}
	return res
}

// openVPNOption is an option that is used, with the number of its parameters.
type openVPNOption struct {
	min, max int
	use      func(r *openVPNReader, args []string) error
}

// openVPNReader holds what is only known at the end of the file: as for the
// client, the last line wins, and proto and port also count for the remotes
// written before them.
type openVPNReader struct {
	conf          openVPNConf
	remotes       [][]string
	proto, forced string
	port          string
	dev, devType  string
	ciphered      bool              // an option names a cipher
	files         map[string]string // option to the name of the file it wants
	authorities   []*x509.Certificate
	chain         []*x509.Certificate
	private       crypto.Signer
	started       bool // a line of an OpenVPN file was seen
}

// openVPNUsed has the options that are read. A block is in openVPNBlocks.
var openVPNUsed = map[string]openVPNOption{
	"client": {0, 0, ignored}, "pull": {0, 0, ignored}, "tls-client": {0, 0, ignored}, "nobind": {0, 0, ignored},
	"dev":           {1, 1, func(r *openVPNReader, a []string) error { r.dev = a[0]; return nil }},
	"dev-type":      {1, 1, func(r *openVPNReader, a []string) error { r.devType = a[0]; return nil }},
	"proto":         {1, 1, func(r *openVPNReader, a []string) error { r.proto = a[0]; return nil }},
	"proto-force":   {1, 1, func(r *openVPNReader, a []string) error { r.forced = a[0]; return nil }},
	"port":          {1, 1, func(r *openVPNReader, a []string) error { r.port = a[0]; return nil }},
	"rport":         {1, 1, func(r *openVPNReader, a []string) error { r.port = a[0]; return nil }},
	"remote":        {1, 3, readRemote},
	"remote-random": {0, 0, func(r *openVPNReader, _ []string) error { r.conf.random = true; return nil }},
	// The path of a file with the login is dropped: the user gives it.
	"auth-user-pass": {0, 1, func(r *openVPNReader, _ []string) error { r.conf.needsLogin = true; return nil }},
	"ca":             {1, 1, wantsFile("ca")},
	"cert":           {1, 1, wantsFile("cert")},
	"key":            {1, 1, wantsFile("key")},
	"tls-crypt":      {1, 1, wantsFile("tls-crypt")},
	"tls-crypt-v2":   {1, 2, wantsFile("tls-crypt-v2")},
	"tls-auth": {1, 2, func(r *openVPNReader, a []string) error {
		if len(a) == 2 {
			if err := readDirection(r, a[1:]); err != nil {
				return err
			}
		}
		return wantsFile("tls-auth")(r, a)
	}},
	"key-direction":         {1, 1, readDirection},
	"auth":                  {1, 1, readAuth},
	"cipher":                {1, 1, readCipher},
	"data-ciphers-fallback": {1, 1, readCipher},
	"data-ciphers":          {1, 1, readCiphers},
	"ncp-ciphers":           {1, 1, readCiphers},
	"verify-x509-name":      {1, 2, readVerifyName},
	"remote-cert-tls":       {1, 1, readCertType("remote-cert-tls")},
	"ns-cert-type":          {1, 1, readCertType("ns-cert-type")},
	// Both name the use of the certificate: our own check of it is as strict.
	"remote-cert-ku":   {0, maxOpenVPNWords, func(r *openVPNReader, _ []string) error { r.conf.remoteCertTLS = true; return nil }},
	"remote-cert-eku":  {1, 1, func(r *openVPNReader, _ []string) error { r.conf.remoteCertTLS = true; return nil }},
	"fragment":         {1, 2, readFragment},
	"mssfix":           {0, 2, readMSSFix},
	"tun-mtu":          {1, 2, readTunMTU},
	"reneg-sec":        {1, 2, readRenegSec},
	"tls-version-min":  {1, 2, readTLSVersion},
	"tls-cert-profile": {1, 1, readTLSProfile},
	"comp-lzo":         {0, 1, readCompLZO},
	"compress":         {0, 1, readCompress},
}

// openVPNBlocks has the options that may be written as <name>...</name>.
var openVPNBlocks = map[string]func(r *openVPNReader, text string) error{
	"ca":           readAuthorities,
	"cert":         readChain,
	"key":          readPrivateKey,
	"tls-auth":     func(r *openVPNReader, text string) (err error) { r.conf.tlsAuth, err = staticKey(text); return err },
	"tls-crypt":    func(r *openVPNReader, text string) (err error) { r.conf.tlsCrypt, err = staticKey(text); return err },
	"tls-crypt-v2": readTLSCryptV2,
	// The login of the file is not kept: the user gives it.
	"auth-user-pass": func(r *openVPNReader, _ string) error { r.conf.needsLogin = true; return nil },
}

// parseOpenVPN reads a .ovpn file. Its errors have a sentence for the window.
func parseOpenVPN(text string) (openVPNConf, error) { return parseOpenVPNAt(text, time.Now()) }

func parseOpenVPNAt(text string, now time.Time) (openVPNConf, error) {
	r, err := readOpenVPN(text)
	if err == nil {
		err = r.finish(now)
	}
	if err != nil {
		return openVPNConf{}, err
	}
	return r.conf, nil
}

// readOpenVPN reads the lines. Only finish tells whether the file can be used.
func readOpenVPN(text string) (*openVPNReader, error) {
	if len(text) > maxOpenVPNFile {
		return nil, errOpenVPNTooLarge
	}
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	if strings.ContainsFunc(text, func(c rune) bool { return c < ' ' && c != '\t' && c != '\r' && c != '\n' || c == 0x7f }) {
		return nil, errNotOpenVPN
	}
	r := &openVPNReader{files: map[string]string{}}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		if len(lines[i]) > maxOpenVPNLine {
			return nil, r.orNotOpenVPN(errOpenVPNLine)
		}
		words, err := splitOption(lines[i])
		if err != nil {
			return nil, r.orNotOpenVPN(err)
		}
		if len(words) == 0 {
			continue
		}
		name := words[0]
		if len(name) > 2 {
			name = strings.TrimPrefix(name, "--")
		}
		if len(words) == 1 && len(name) > 2 && name[0] == '<' && name[len(name)-1] == '>' {
			name = name[1 : len(name)-1]
			// As the client does: the first line that starts with the end tag.
			end := slices.IndexFunc(lines[i+1:], func(l string) bool {
				return strings.HasPrefix(strings.TrimLeft(l, " \t\r"), "</"+name+">")
			})
			if end < 0 {
				return nil, r.orNotOpenVPN(errOpenVPNLine)
			}
			err = r.block(name, strings.Join(lines[i+1:i+1+end], "\n"))
			i += end + 1
		} else {
			if name == "setenv" && len(words) > 2 && words[1] == "opt" { // "if the client knows it"
				words = words[2:]
				name = words[0]
			}
			err = r.option(name, words[1:])
		}
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

// maxCompanions is how many other files may come with a .ovpn file.
const maxCompanions = 4

// companion is a certificate or key file chosen with a .ovpn file that names it.
type companion struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// openVPNFileOptions name a file, unless they are written as a block.
var openVPNFileOptions = []string{"ca", "cert", "key", "tls-auth", "tls-crypt", "tls-crypt-v2"}

// withCompanions adds to a .ovpn file the companions that it names, as blocks at
// its end: as for the client, the last one of an option wins. The result needs no
// other file. Only the names are compared, without the folders that the file may
// give, and never to the disk. One that is not named is left out, and one that is
// missing is an error of parseOpenVPN, as are those of the file itself.
func withCompanions(text string, companions []companion) (string, error) {
	if len(companions) > maxCompanions {
		return "", errBadRequest
	}
	for i, c := range companions {
		if len(c.Text) > maxOpenVPNFile {
			return "", errOpenVPNTooLarge
		}
		if c.Name == "" || c.Name == "." || c.Name == ".." || strings.ContainsAny(c.Name, `/\`) || hasControl(c.Name) ||
			slices.ContainsFunc(companions[:i], func(other companion) bool { return strings.EqualFold(other.Name, c.Name) }) {
			return "", errBadRequest // not the name of a file, or twice the same
		}
	}
	r, err := readOpenVPN(text)
	if err != nil {
		return text, nil
	}
	var b strings.Builder
	b.WriteString(text)
	for _, option := range openVPNFileOptions {
		name := r.files[option]
		name = name[strings.LastIndexAny(name, `/\`)+1:]
		i := slices.IndexFunc(companions, func(c companion) bool { return strings.EqualFold(c.Name, name) })
		if i < 0 {
			continue
		}
		content := strings.ReplaceAll(strings.TrimPrefix(companions[i].Text, "\ufeff"), "\r\n", "\n")
		if strings.Contains(content, "</") || strings.ContainsFunc(content, func(c rune) bool { return c < ' ' && c != '\t' && c != '\n' || c == 0x7f }) {
			if option == "ca" || option == "cert" {
				return "", errOpenVPNBadCert
			}
			return "", errOpenVPNBadKey
		}
		fmt.Fprintf(&b, "\n<%s>\n%s\n</%s>\n", option, content, option)
	}
	return b.String(), nil
}

// orNotOpenVPN is err once one line was understood.
func (r *openVPNReader) orNotOpenVPN(err error) error {
	if !r.started {
		return errNotOpenVPN
	}
	return err
}

func (r *openVPNReader) option(name string, args []string) error {
	if o, ok := openVPNUsed[name]; ok {
		r.started = true
		if len(args) < o.min || len(args) > o.max {
			return refusedValue.of(name)
		}
		return o.use(r, args)
	}
	if slices.Contains(openVPNDropped, name) {
		r.started = true
		return nil
	}
	if why, ok := openVPNRefused[name]; ok {
		if (name == "up" || name == "down") && len(args) > 0 {
			script := strings.Fields(args[0])
			if len(script) == 1 && slices.Contains(resolverScripts, script[0][strings.LastIndexAny(script[0], `/\`)+1:]) {
				return nil
			}
		}
		return why.of(name)
	}
	return r.orNotOpenVPN(errOpenVPNUnknown)
}

func (r *openVPNReader) block(name, text string) error {
	if read, ok := openVPNBlocks[name]; ok {
		r.started = true
		delete(r.files, name)
		return read(r, text)
	}
	if why, ok := openVPNRefused[name]; ok {
		return why.of(name)
	}
	return r.orNotOpenVPN(errOpenVPNUnknown)
}

// finish checks what the lines say together.
func (r *openVPNReader) finish(now time.Time) error {
	c := &r.conf
	if !r.started {
		return errNotOpenVPN
	}
	if r.devType != "tun" && (r.devType != "" || r.dev != "" && !strings.HasPrefix(r.dev, "tun")) {
		return errOpenVPNTap
	}
	if err := r.readRemotes(); err != nil {
		return err
	}
	for _, option := range openVPNFileOptions {
		if file, ok := r.files[option]; ok {
			return newOpenVPNError(codeInvalidFile, "needs another file ("+option+")", missingFile(file))
		}
	}
	keys := 0
	for _, k := range []string{c.tlsAuth, c.tlsCrypt, c.tlsCryptV2} {
		if k != "" {
			keys++
		}
	}
	switch {
	case c.ca == "":
		return errOpenVPNNoCA
	case !slices.ContainsFunc(r.authorities, func(a *x509.Certificate) bool { return now.Before(a.NotAfter) }):
		return errOpenVPNExpired // an old one beside the one in use is normal
	case keys > 1:
		return errOpenVPNTwoTLSKeys
	case (c.cert == "") != (c.key == ""), c.cert == "" && !c.needsLogin:
		return errOpenVPNNoLogin
	case r.ciphered && len(c.ciphers) == 0:
		return errOpenVPNCipher
	}
	if c.cert != "" {
		public, ok := r.chain[0].PublicKey.(interface{ Equal(crypto.PublicKey) bool })
		if !ok || !public.Equal(r.private.Public()) {
			return errOpenVPNBadKey
		}
	}
	return nil
}

func missingFile(name string) string {
	name = cleanFileName(name)
	if name == "" {
		return "This file needs another file with a certificate or a key. Add it with the .ovpn file."
	}
	return fmt.Sprintf("This file needs %q. Add it with the .ovpn file.", name)
}

func ignored(*openVPNReader, []string) error { return nil }

func wantsFile(option string) func(*openVPNReader, []string) error {
	return func(r *openVPNReader, args []string) error {
		r.files[option] = args[0]
		return nil
	}
}

func readRemote(r *openVPNReader, args []string) error {
	if len(r.remotes) == maxOpenVPNRemotes {
		return errOpenVPNManyRemote
	}
	r.remotes = append(r.remotes, args)
	return nil
}

// readRemotes keeps the servers with IPv4, and the forced protocol if there is one.
func (r *openVPNReader) readRemotes() error {
	if len(r.remotes) == 0 {
		return errOpenVPNNoRemote
	}
	forced := ""
	if r.forced != "" {
		var err error
		if forced, _, err = readProto(r.forced); err != nil {
			return refusedValue.of("proto-force")
		}
	}
	var why error = errOpenVPNNoRemote
	for _, args := range r.remotes {
		host, port, proto := args[0], r.port, r.proto
		if len(args) > 1 {
			port = args[1]
		}
		if len(args) > 2 {
			proto = args[2]
		}
		res := openVPNRemote{host: host, port: defaultOpenVPNPort, proto: protoUDP}
		ipv6 := false
		if proto != "" {
			var err error
			if res.proto, ipv6, err = readProto(proto); err != nil {
				return err
			}
		}
		if port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 {
				return errOpenVPNBadRemote
			}
			res.port = uint16(n)
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			ip = ip.Unmap()
			if checkHost(ip) != nil {
				return errOpenVPNBadRemote
			}
			ipv6 = ipv6 || !ip.Is4()
			res.host = ip.String()
		} else if !isServerName(host) {
			return errOpenVPNBadRemote
		}
		switch {
		case ipv6:
			why = errOpenVPNIPv6
		case forced == "" || forced == res.proto:
			r.conf.remotes = append(r.conf.remotes, res)
		}
	}
	if len(r.conf.remotes) == 0 {
		return why
	}
	return nil
}

func readProto(s string) (proto string, ipv6 bool, err error) {
	switch s {
	case "udp", "udp4":
		return protoUDP, false, nil
	case "tcp", "tcp4", "tcp-client", "tcp4-client":
		return protoTCP, false, nil
	case "udp6":
		return protoUDP, true, nil
	case "tcp6", "tcp6-client":
		return protoTCP, true, nil
	}
	return "", false, refusedValue.of("proto")
}

// isServerName accepts a DNS name that can't be taken for an address nor for this
// machine.
func isServerName(s string) bool {
	s = strings.TrimSuffix(s, ".")
	labels := strings.Split(s, ".")
	last := strings.ToLower(labels[len(labels)-1])
	if len(s) > 253 || last == "localhost" || !strings.ContainsAny(last, "abcdefghijklmnopqrstuvwxyz") || strings.HasPrefix(last, "0x") {
		return false
	}
	return !slices.ContainsFunc(labels, func(l string) bool {
		return l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' || !onlyHas(l, "-_")
	})
}

// onlyHas reports whether s has only ASCII letters, digits and the characters of more.
func onlyHas(s, more string) bool {
	return !strings.ContainsFunc(s, func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && !strings.ContainsRune(more, c)
	})
}

func readDirection(r *openVPNReader, args []string) error {
	if args[0] != "0" && args[0] != "1" {
		return refusedValue.of("key-direction")
	}
	r.conf.keyDirection = args[0]
	return nil
}

func readAuth(r *openVPNReader, args []string) error {
	name := strings.ToUpper(args[0])
	if !slices.Contains([]string{"SHA1", "SHA224", "SHA256", "SHA384", "SHA512"}, name) {
		return errOpenVPNAuth
	}
	r.conf.auth = name
	return nil
}

// readTLSVersion and readTLSProfile keep what is stricter than the default of the
// client, and leave the default for what is weaker.
func readTLSVersion(r *openVPNReader, args []string) error {
	highest := len(args) == 2
	if highest && args[1] != "or-highest" {
		return refusedValue.of("tls-version-min")
	}
	switch v := args[0]; {
	case v == "1.0", v == "1.1":
		r.conf.tlsVersion = ""
	case v == "1.2", v == "1.3":
		r.conf.tlsVersion = v
	case highest: // one that the client does not know: its highest
		r.conf.tlsVersion = "1.3"
	default:
		return refusedValue.of("tls-version-min")
	}
	return nil
}

func readTLSProfile(r *openVPNReader, args []string) error {
	switch args[0] {
	case "insecure", "legacy":
		r.conf.tlsProfile = ""
	case "preferred", "suiteb":
		r.conf.tlsProfile = args[0]
	default:
		return refusedValue.of("tls-cert-profile")
	}
	return nil
}

// openVPNCiphers has those of our client that are still safe.
var openVPNCiphers = []string{"AES-256-GCM", "AES-192-GCM", "AES-128-GCM", "CHACHA20-POLY1305", "AES-256-CBC", "AES-192-CBC", "AES-128-CBC"}

// findCipher returns our own spelling, "" when it is not one of openVPNCiphers.
func findCipher(s string) string {
	if i := slices.Index(openVPNCiphers, strings.ToUpper(s)); i >= 0 {
		return openVPNCiphers[i]
	}
	return ""
}

func (r *openVPNReader) addCipher(name string) {
	if name != "" && !slices.Contains(r.conf.ciphers, name) {
		r.conf.ciphers = append(r.conf.ciphers, name)
	}
}

func readCipher(r *openVPNReader, args []string) error {
	if strings.EqualFold(args[0], "none") {
		return errOpenVPNCipher
	}
	r.ciphered = true
	r.conf.fallback = findCipher(args[0])
	r.addCipher(r.conf.fallback)
	return nil
}

func readCiphers(r *openVPNReader, args []string) error {
	r.ciphered = true
	for _, s := range strings.Split(args[0], ":") {
		r.addCipher(findCipher(strings.TrimPrefix(s, "?")))
	}
	return nil
}

func readVerifyName(r *openVPNReader, args []string) error {
	kind := "subject"
	if len(args) == 2 {
		kind = args[1]
	}
	if args[0] == "" || len(args[0]) > maxVerifyName || !onlyHas(args[0], " ._=,:@/*-") ||
		!slices.Contains([]string{"subject", "name", "name-prefix"}, kind) {
		return refusedValue.of("verify-x509-name")
	}
	r.conf.verifyName, r.conf.verifyType = args[0], kind
	return nil
}

func readCertType(option string) func(*openVPNReader, []string) error {
	return func(r *openVPNReader, args []string) error {
		if args[0] != "server" {
			return refusedValue.of(option)
		}
		r.conf.remoteCertTLS = true
		return nil
	}
}

// size reads "n" or "n <kind>", and writes it again.
func size(option string, args, kinds []string) (n int, text string, err error) {
	n, err = strconv.Atoi(args[0])
	if err != nil || n < 0 || len(args) > 1 && !slices.Contains(kinds, args[1]) {
		return 0, "", refusedValue.of(option)
	}
	return n, strings.Join(append([]string{strconv.Itoa(n)}, args[1:]...), " "), nil
}

// readFragment is never dropped: the server must have the same.
func readFragment(r *openVPNReader, args []string) error {
	n, text, err := size("fragment", args, []string{"mtu"})
	if err == nil && (n < 576 || n > maxMTU) {
		err = refusedValue.of("fragment")
	}
	r.conf.fragment = text
	return err
}

func readMSSFix(r *openVPNReader, args []string) error {
	r.conf.mssfix = ""
	if len(args) == 0 {
		return nil // the client's default
	}
	n, text, err := size("mssfix", args, []string{"mtu", "fixed"})
	if err == nil && (n == 0 || n >= 576 && n <= maxMTU) {
		r.conf.mssfix = text
	}
	return err
}

func readTunMTU(r *openVPNReader, args []string) error {
	r.conf.tunMTU = ""
	n, text, err := size("tun-mtu", args[:1], nil)
	if err == nil && n >= minMTU && n <= maxMTU {
		r.conf.tunMTU = text
	}
	return err
}

func readRenegSec(r *openVPNReader, args []string) error {
	r.conf.renegSec = ""
	n, text, err := size("reneg-sec", args[:1], nil)
	if err == nil && (n == 0 || n >= 300 && n <= 86400) {
		r.conf.renegSec = text
	}
	return err
}

// readCompLZO: whatever its value, a packet that is not compressed looks the
// same, and we never compress. A server that does is found out when connected.
func readCompLZO(r *openVPNReader, args []string) error {
	if len(args) == 1 && !slices.Contains([]string{"yes", "no", "adaptive"}, args[0]) {
		return refusedValue.of("comp-lzo")
	}
	r.conf.compression = "comp-lzo no"
	return nil
}

func readCompress(r *openVPNReader, args []string) error {
	kind := "stub"
	if len(args) == 1 {
		kind = args[0]
	}
	switch kind {
	case "stub", "stub-v2":
		r.conf.compression = "compress " + kind
	case "none", "migrate":
		r.conf.compression = ""
	case "lzo", "lz4", "lz4-v2":
		return errOpenVPNCompressed
	default:
		return refusedValue.of("compress")
	}
	return nil
}

// certificates decodes a block of 1 to most certificates and encodes it again.
func certificates(text string, most int) ([]*x509.Certificate, string, error) {
	var list []*x509.Certificate
	var out strings.Builder
	for rest := []byte(text); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if len(list) == most || b.Type != "CERTIFICATE" && b.Type != "X509 CERTIFICATE" || len(b.Bytes) > maxDER {
			return nil, "", errOpenVPNBadCert
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, "", errOpenVPNBadCert
		}
		list = append(list, c)
		out.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
	}
	if len(list) == 0 {
		return nil, "", errOpenVPNBadCert
	}
	return list, out.String(), nil
}

func readAuthorities(r *openVPNReader, text string) (err error) {
	r.authorities, r.conf.ca, err = certificates(text, maxAuthorities)
	return err
}

func readChain(r *openVPNReader, text string) (err error) {
	r.chain, r.conf.cert, err = certificates(text, maxChain)
	return err
}

func readPrivateKey(r *openVPNReader, text string) error {
	b, rest := pem.Decode([]byte(text))
	if b != nil && b.Type == "EC PARAMETERS" { // openssl writes it before the key
		b, _ = pem.Decode(rest)
	}
	if b == nil || len(b.Bytes) > maxDER {
		return errOpenVPNBadKey
	}
	if b.Type == "ENCRYPTED PRIVATE KEY" || b.Headers["DEK-Info"] != "" {
		return errOpenVPNEncrypted
	}
	var key any
	var err error
	switch b.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(b.Bytes)
	default:
		return errOpenVPNBadKey
	}
	signer, ok := key.(crypto.Signer)
	if err != nil || !ok {
		return errOpenVPNBadKey
	}
	r.private = signer
	r.conf.key = string(pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes}))
	return nil
}

const (
	staticKeyBegin = "-----BEGIN OpenVPN Static key V1-----"
	staticKeyEnd   = "-----END OpenVPN Static key V1-----"
	staticKeySize  = 256
	staticKeyLine  = 16
	tlsCryptV2Type = "OpenVPN tls-crypt-v2 client key"
)

// staticKey reads a static key and writes it again, 16 bytes a line.
func staticKey(text string) (string, error) {
	_, text, ok := strings.Cut(text, staticKeyBegin)
	text, _, end := strings.Cut(text, staticKeyEnd)
	key, err := hex.DecodeString(strings.Join(strings.Fields(text), ""))
	if !ok || !end || err != nil || len(key) != staticKeySize {
		return "", errOpenVPNBadKey
	}
	var out strings.Builder
	out.WriteString(staticKeyBegin + "\n")
	for line := range slices.Chunk(key, staticKeyLine) {
		out.WriteString(hex.EncodeToString(line) + "\n")
	}
	out.WriteString(staticKeyEnd + "\n")
	return out.String(), nil
}

// readTLSCryptV2: a key of 256 bytes, then the same wrapped by the server with
// its data, up to 1 KB.
func readTLSCryptV2(r *openVPNReader, text string) error {
	b, _ := pem.Decode([]byte(text))
	if b == nil || b.Type != tlsCryptV2Type || len(b.Bytes) <= 2*staticKeySize || len(b.Bytes) > staticKeySize+1<<10 {
		return errOpenVPNBadKey
	}
	r.conf.tlsCryptV2 = string(pem.EncodeToMemory(&pem.Block{Type: tlsCryptV2Type, Bytes: b.Bytes}))
	return nil
}

// splitOption cuts a line as the client does (parse_line in its options.c): the
// words are separated by spaces, may be between quotes, and a word that starts
// with # or ; ends the line. A backslash is only for a space, a backslash or a
// double quote; it is an ordinary character between single quotes.
func splitOption(line string) ([]string, error) {
	const (
		between = iota
		plain
		double
		single
	)
	var words []string
	var word []byte
	state, escaped := between, false
	for i := 0; i <= len(line); i++ {
		c := byte('\n') // the end of the line is a space
		if i < len(line) {
			c = line[i]
		}
		space := c == ' ' || c == '\t' || c == '\r' || i == len(line)
		if c == '\\' && !escaped && state != single {
			escaped = true
			continue
		}
		out, done := false, false
		switch state {
		case between:
			switch {
			case space:
			case c == '#' || c == ';':
				return words, nil
			case c == '"' && !escaped:
				state = double
			case c == '\'' && !escaped:
				state = single
			default:
				state, out = plain, true
			}
		case plain:
			done = space && (!escaped || i == len(line))
			out = !done
		case double:
			done = c == '"' && !escaped
			out = !done
		case single:
			done = c == '\''
			out = !done
		}
		if i == len(line) && (escaped || state == double || state == single) {
			return nil, errOpenVPNLine
		}
		if escaped && out && !space && c != '\\' && c != '"' {
			return nil, errOpenVPNLine
		}
		escaped = false
		if out {
			word = append(word, c)
		}
		if done {
			words, word, state = append(words, string(word)), nil, between
		}
		if len(word) > maxOpenVPNWord || len(words) > maxOpenVPNWords {
			return nil, errOpenVPNLine
		}
	}
	return words, nil
}
