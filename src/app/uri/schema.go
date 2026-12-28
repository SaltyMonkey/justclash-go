package uri

// Proxy is a sealed marker interface implemented by all typed Mihomo proxy structs in this package.
type Proxy interface {
	isProxy()
}

// BaseProxy holds common Mihomo outbound fields shared by all URI-parsed proxies.
type BaseProxy struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	Server        string `json:"server,omitempty"`
	Port          int    `json:"port,omitzero"`
	UDP           bool   `json:"udp,omitzero"`
	DialerProxy   string `json:"dialer-proxy,omitempty"`
	InterfaceName string `json:"interface-name,omitempty"`
	RoutingMark   uint32 `json:"routing-mark,omitzero"`
	IPVersion     string `json:"ip-version,omitempty"`
}

func (BaseProxy) isProxy() {}

// DirectProxy represents a synthetic Mihomo direct outbound.
type DirectProxy struct {
	BaseProxy
}

// Socks5Proxy represents a Mihomo socks5 outbound.
type Socks5Proxy struct {
	BaseProxy
	ResolveDestination bool   `json:"resolve-destination,omitzero"`
	Username           string `json:"username,omitempty"`
	Password           string `json:"password,omitempty"`
}

// HTTPProxy represents a Mihomo HTTP CONNECT outbound, optionally over TLS.
type HTTPProxy struct {
	BaseProxy
	TLS      bool   `json:"tls,omitzero"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// SSHProxy represents a Mihomo ssh outbound.
type SSHProxy struct {
	BaseProxy
	Username             string   `json:"username"`
	Password             string   `json:"password,omitempty"`
	PrivateKey           string   `json:"private-key,omitempty"`
	PrivateKeyPassphrase string   `json:"private-key-passphrase,omitempty"`
	HostKey              []string `json:"host-key,omitempty"`
	HostKeyAlgorithms    []string `json:"host-key-algorithms,omitempty"`
}

// MieruProxy represents a Mihomo mieru outbound.
type MieruProxy struct {
	BaseProxy
	HandshakeMode  string `json:"handshake-mode,omitempty"`
	Transport      string `json:"transport,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	Multiplexing   string `json:"multiplexing,omitempty"`
	TrafficPattern string `json:"traffic-pattern,omitempty"`
	PortRange      string `json:"port-range,omitempty"`
}

// SudokuHTTPMask represents the nested httpmask options on a sudoku outbound.
type SudokuHTTPMask struct {
	Disable   any    `json:"disable,omitempty"`
	Mode      string `json:"mode,omitempty"`
	TLS       any    `json:"tls,omitempty"`
	Host      string `json:"host,omitempty"`
	PathRoot  string `json:"path-root,omitempty"`
	Multiplex string `json:"multiplex,omitempty"`
}

// SudokuProxy represents a Mihomo sudoku v1 outbound.
type SudokuProxy struct {
	BaseProxy
	Key                string          `json:"key"`
	AEADMethod         string          `json:"aead-method"`
	TableType          string          `json:"table-type"`
	CustomTable        string          `json:"custom-table,omitempty"`
	CustomTables       []any           `json:"custom-tables,omitempty"`
	PaddingMin         int             `json:"padding-min"`
	PaddingMax         int             `json:"padding-max"`
	EnablePureDownlink bool            `json:"enable-pure-downlink"`
	HTTPMask           *SudokuHTTPMask `json:"httpmask,omitempty"`
}

// SudokuV2Proxy represents a Mihomo sudoku v2 (tsudoku) outbound.
// Mihomo v1.19.36 accepts only disable, tls, and host in httpmask;
// mode, path-root, multiplex, and path strings inside host are rejected
// by newSudokuV2 (it hardcodes Path: "/" even though httpht.NewDialer supports a URL prefix).
type SudokuV2Proxy struct {
	BaseProxy
	Key         string          `json:"key"`
	ServerKey   string          `json:"server-key"`
	PaddingRate *float64        `json:"padding-rate,omitempty"` // in [0, 1]
	TableType   string          `json:"table-type,omitempty"`   // "prefer_ascii" (default) or "prefer_entropy"
	UDPMode     string          `json:"udp-mode,omitempty"`     // "on" (default), "off", or "force"
	Conns       int             `json:"conns,omitempty"`        // sessions in the pool, default 2
	HTTPMask    *SudokuHTTPMask `json:"httpmask,omitempty"`     // v2 uses only disable, tls, and host
}

// Hysteria2Proxy represents a Mihomo hysteria2 outbound.
type Hysteria2Proxy struct {
	BaseProxy
	Password           string   `json:"password,omitempty"`
	SNI                string   `json:"sni,omitempty"`
	SkipCertVerify     bool     `json:"skip-cert-verify,omitzero"`
	NameCertVerify     string   `json:"name-cert-verify,omitempty"`
	Obfs               string   `json:"obfs,omitempty"`
	ObfsPassword       string   `json:"obfs-password,omitempty"`
	ObfsMinPacketSize  *int     `json:"obfs-min-packet-size,omitzero"`
	ObfsMaxPacketSize  *int     `json:"obfs-max-packet-size,omitzero"`
	Up                 any      `json:"up,omitempty"`
	Down               any      `json:"down,omitempty"`
	BBRProfile         string   `json:"bbr-profile,omitempty"`
	Ports              string   `json:"ports,omitempty"`
	HopInterval        any      `json:"hop-interval,omitempty"`
	ALPN               []string `json:"alpn,omitempty"`
	Fingerprint        string   `json:"fingerprint,omitempty"`
	HandshakeTimeout   *int     `json:"handshake-timeout,omitzero"`
	ECHOpts            *ECHOpts `json:"ech-opts,omitempty"`
}

// TrojanProxy represents a Mihomo trojan outbound.
type TrojanProxy struct {
	BaseProxy
	Password          string       `json:"password"`
	Network           string       `json:"network"`
	TLS               bool         `json:"tls"`
	SNI               string       `json:"sni,omitempty"`
	SkipCertVerify    bool         `json:"skip-cert-verify,omitzero"`
	NameCertVerify    string       `json:"name-cert-verify,omitempty"`
	Fingerprint       string       `json:"fingerprint,omitempty"`
	Flow              string       `json:"flow,omitempty"`
	ClientFingerprint string       `json:"client-fingerprint,omitempty"`
	ALPN              []string     `json:"alpn,omitempty"`
	ECHOpts           *ECHOpts     `json:"ech-opts,omitempty"`
	TLSWrappers
	RealityOpts       *RealityOpts `json:"reality-opts,omitempty"`
	WSOpts            *WSOpts      `json:"ws-opts,omitempty"`
	GRPCOpts          *GRPCOpts    `json:"grpc-opts,omitempty"`
}

// ShadowsocksProxy represents a Mihomo ss outbound.
type ShadowsocksProxy struct {
	BaseProxy
	Cipher            string `json:"cipher"`
	Password          string `json:"password"`
	UDPOverTCP        bool   `json:"udp-over-tcp,omitzero"`
	UDPOverTCPVersion *int   `json:"udp-over-tcp-version,omitzero"`
	Plugin            string `json:"plugin,omitempty"`
	PluginOpts        any    `json:"plugin-opts,omitempty"`
	ClientFingerprint string `json:"client-fingerprint,omitempty"`
}

// SSObfsOpts represents plugin-opts for the obfs plugin.
type SSObfsOpts struct {
	Mode string `json:"mode"`
	Host string `json:"host,omitempty"`
}

// SSV2RayPluginOpts represents plugin-opts for v2ray-plugin and gost-plugin.
type SSV2RayPluginOpts struct {
	Mode           string         `json:"mode"`
	TLS            bool           `json:"tls,omitzero"`
	Host           string         `json:"host,omitempty"`
	Path           string         `json:"path,omitempty"`
	Mux            *bool          `json:"mux,omitzero"`
	SkipCertVerify bool           `json:"skip-cert-verify,omitzero"`
	NameCertVerify string         `json:"name-cert-verify,omitempty"`
	Fingerprint    string         `json:"fingerprint,omitempty"`
	Certificate    string         `json:"certificate,omitempty"`
	PrivateKey     string         `json:"private-key,omitempty"`
	Headers        map[string]any `json:"headers,omitempty"`
}

// SSShadowTLSOpts represents plugin-opts for the shadow-tls plugin.
type SSShadowTLSOpts struct {
	Version  int      `json:"version"`
	Host     string   `json:"host,omitempty"`
	Password string   `json:"password,omitempty"`
	ALPN     []string `json:"alpn,omitempty"`
}

// SSJLSOpts represents plugin-opts for the jls plugin.
type SSJLSOpts struct {
	Host     string `json:"host,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// VMessProxy represents a Mihomo vmess outbound.
type VMessProxy struct {
	BaseProxy
	UUID              string       `json:"uuid"`
	AlterID           int          `json:"alterId"`
	Cipher            string       `json:"cipher"`
	Network           string       `json:"network"`
	PacketAddr        bool         `json:"packet-addr,omitzero"`
	XUDP              bool         `json:"xudp,omitzero"`
	TFO               bool         `json:"tfo,omitzero"`
	TLS               bool         `json:"tls,omitzero"`
	ServerName        string       `json:"servername,omitempty"`
	SkipCertVerify    bool         `json:"skip-cert-verify,omitzero"`
	NameCertVerify    string       `json:"name-cert-verify,omitempty"`
	Fingerprint       string       `json:"fingerprint,omitempty"`
	Certificate       string       `json:"certificate,omitempty"`
	PrivateKey        string       `json:"private-key,omitempty"`
	ClientFingerprint string       `json:"client-fingerprint,omitempty"`
	ALPN              []string     `json:"alpn,omitempty"`
	TLSWrappers
	RealityOpts       *RealityOpts `json:"reality-opts,omitempty"`
	ECHOpts           *ECHOpts     `json:"ech-opts,omitempty"`
	WSOpts            *WSOpts      `json:"ws-opts,omitempty"`
	GRPCOpts          *GRPCOpts    `json:"grpc-opts,omitempty"`
	H2Opts            *H2Opts      `json:"h2-opts,omitempty"`
	HTTPOpts          *HTTPOpts    `json:"http-opts,omitempty"`
}

// VLESSProxy represents a Mihomo vless outbound.
type VLESSProxy struct {
	BaseProxy
	UUID              string       `json:"uuid"`
	Encryption        string       `json:"encryption"`
	Network           string       `json:"network"`
	PacketAddr        bool         `json:"packet-addr,omitzero"`
	XUDP              bool         `json:"xudp,omitzero"`
	TFO               bool         `json:"tfo,omitzero"`
	TLS               bool         `json:"tls,omitzero"`
	ServerName        string       `json:"servername,omitempty"`
	SkipCertVerify    bool         `json:"skip-cert-verify,omitzero"`
	NameCertVerify    string       `json:"name-cert-verify,omitempty"`
	Fingerprint       string       `json:"fingerprint,omitempty"`
	Certificate       string       `json:"certificate,omitempty"`
	PrivateKey        string       `json:"private-key,omitempty"`
	ClientFingerprint string       `json:"client-fingerprint,omitempty"`
	ALPN              []string     `json:"alpn,omitempty"`
	TLSWrappers
	RealityOpts       *RealityOpts `json:"reality-opts,omitempty"`
	ECHOpts           *ECHOpts     `json:"ech-opts,omitempty"`
	Flow              string       `json:"flow,omitempty"`
	WSOpts            *WSOpts      `json:"ws-opts,omitempty"`
	GRPCOpts          *GRPCOpts    `json:"grpc-opts,omitempty"`
	H2Opts            *H2Opts      `json:"h2-opts,omitempty"`
	HTTPOpts          *HTTPOpts    `json:"http-opts,omitempty"`
	XHTTPOpts         *XHTTPOpts   `json:"xhttp-opts,omitempty"`
}

// ECHOpts configures Encrypted Client Hello.
type ECHOpts struct {
	Enable bool   `json:"enable"`
	Config string `json:"config"`
}

// RealityOpts configures REALITY TLS camouflage.
type RealityOpts struct {
	SupportX25519MLKEM768 *bool  `json:"support-x25519mlkem768,omitzero"`
	PublicKey             string `json:"public-key"`
	ShortID               string `json:"short-id,omitempty"`
	SpiderX               string `json:"spider-x,omitempty"`
}

// TLSWrappers holds optional TLS wrapper settings embedded in proxy structs.
type TLSWrappers struct {
	ShadowTLSOpts *ShadowTLSOpts `json:"shadow-tls-opts,omitempty"`
	RestlsOpts    *RestlsOpts    `json:"restls-opts,omitempty"`
	JLSOpts       *JLSOpts       `json:"jls-opts,omitempty"`
}

// ShadowTLSOpts configures shadow-tls wrapping on trojan/vmess/vless proxies.
type ShadowTLSOpts struct {
	Version  int    `json:"version"`
	Password string `json:"password"`
}

// RestlsOpts configures restls wrapping.
type RestlsOpts struct {
	Password     string `json:"password"`
	VersionHint  string `json:"version-hint,omitempty"`
	RestlsScript string `json:"restls-script,omitempty"`
}

// JLSOpts configures jls wrapping.
type JLSOpts struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password"`
}

// WSOpts configures WebSocket / HTTPUpgrade transport.
type WSOpts struct {
	Path                     string         `json:"path"`
	Headers                  map[string]any `json:"headers,omitempty"`
	V2RayHTTPUpgrade         bool           `json:"v2ray-http-upgrade,omitzero"`
	V2RayHTTPUpgradeFastOpen bool           `json:"v2ray-http-upgrade-fast-open,omitzero"`
	MaxEarlyData             int            `json:"max-early-data,omitzero"`
	EarlyDataHeaderName      string         `json:"early-data-header-name,omitempty"`
}

// GRPCOpts configures gRPC transport.
type GRPCOpts struct {
	GRPCServiceName string `json:"grpc-service-name"`
	GRPCUserAgent   string `json:"grpc-user-agent,omitempty"`
	PingInterval    *int   `json:"ping-interval,omitzero"`
}

// H2Opts configures HTTP/2 transport.
type H2Opts struct {
	Path string   `json:"path"`
	Host []string `json:"host,omitempty"`
}

// HTTPOpts configures HTTP/1.1 transport.
type HTTPOpts struct {
	Path    []string            `json:"path"`
	Headers map[string][]string `json:"headers,omitempty"`
	Method  string              `json:"method,omitempty"`
}

// XHTTPOpts configures XHTTP (SplitHTTP) transport for VLESS.
type XHTTPOpts struct {
	Path                      string                 `json:"path"`
	Host                      string                 `json:"host,omitempty"`
	Mode                      string                 `json:"mode,omitempty"`
	Headers                   map[string]any         `json:"headers,omitempty"`
	NoGRPCHeader              any                    `json:"no-grpc-header,omitempty"`
	XPaddingBytes             string                 `json:"x-padding-bytes,omitempty"`
	SCMaxEachPostBytes        string                 `json:"sc-max-each-post-bytes,omitempty"`
	SCMinPostsIntervalMs      string                 `json:"sc-min-posts-interval-ms,omitempty"`
	SessionPlacement          string                 `json:"session-placement,omitempty"`
	SessionKey                string                 `json:"session-key,omitempty"`
	SessionTable              string                 `json:"session-table,omitempty"`
	SessionLength             string                 `json:"session-length,omitempty"`
	XPaddingObfsMode          any                    `json:"x-padding-obfs-mode,omitempty"`
	XPaddingKey               string                 `json:"x-padding-key,omitempty"`
	XPaddingHeader            string                 `json:"x-padding-header,omitempty"`
	XPaddingPlacement         string                 `json:"x-padding-placement,omitempty"`
	XPaddingMethod            string                 `json:"x-padding-method,omitempty"`
	UplinkHTTPMethod          string                 `json:"uplink-http-method,omitempty"`
	SeqPlacement              string                 `json:"seq-placement,omitempty"`
	SeqKey                    string                 `json:"seq-key,omitempty"`
	UplinkDataPlacement       string                 `json:"uplink-data-placement,omitempty"`
	UplinkDataKey             string                 `json:"uplink-data-key,omitempty"`
	UplinkChunkSize           string                 `json:"uplink-chunk-size,omitempty"`
	MaxReceiveBufferPerStream *int64                 `json:"max-receive-buffer-per-stream,omitzero"`
	ReuseSettings             *XHTTPReuseSettings    `json:"reuse-settings,omitempty"`
	DownloadSettings          *XHTTPDownloadSettings `json:"download-settings,omitempty"`
}

// XHTTPReuseSettings configures XMUX / connection reuse for XHTTP.
type XHTTPReuseSettings struct {
	MaxConnections   string   `json:"max-connections,omitempty"`
	MaxConcurrency   string   `json:"max-concurrency,omitempty"`
	CMaxReuseTimes   string   `json:"c-max-reuse-times,omitempty"`
	HMaxRequestTimes string   `json:"h-max-request-times,omitempty"`
	HMaxReusableSecs string   `json:"h-max-reusable-secs,omitempty"`
	HKeepAlivePeriod *float64 `json:"h-keep-alive-period,omitzero"`
}

// XHTTPDownloadSettings configures split downlink settings for XHTTP.
type XHTTPDownloadSettings struct {
	Path                      string              `json:"path,omitempty"`
	Host                      string              `json:"host,omitempty"`
	Headers                   map[string]any      `json:"headers,omitempty"`
	ReuseSettings             *XHTTPReuseSettings `json:"reuse-settings,omitempty"`
	Server                    string              `json:"server,omitempty"`
	Port                      int                 `json:"port,omitzero"`
	TLS                       *bool               `json:"tls,omitzero"`
	ALPN                      []string            `json:"alpn,omitempty"`
	SkipCertVerify            *bool               `json:"skip-cert-verify,omitzero"`
	NameCertVerify            string              `json:"name-cert-verify,omitempty"`
	Fingerprint               string              `json:"fingerprint,omitempty"`
	ECHOpts                   *ECHOpts            `json:"ech-opts,omitempty"`
	RealityOpts               *RealityOpts        `json:"reality-opts,omitempty"`
	ServerName                string              `json:"servername,omitempty"`
	ClientFingerprint         string              `json:"client-fingerprint,omitempty"`
	MaxReceiveBufferPerStream *int64              `json:"max-receive-buffer-per-stream,omitzero"`
}
