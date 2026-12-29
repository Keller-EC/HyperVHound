// Package wmi runs read-only WQL queries on a remote host over DCOM.
package wmi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/oiweiwei/go-msrpc/dcerpc"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/iactivation/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/iobjectexporter/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/iremunknown2/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/oaut"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/wmi"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/wmi/iwbemfetchsmartenum/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/wmi/iwbemlevel1login/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/wmi/iwbemservices/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/wmi/iwbemwcosmartenum/v0"
	"github.com/oiweiwei/go-msrpc/msrpc/dcom/wmio"
	"github.com/oiweiwei/go-msrpc/msrpc/erref/hresult"

	"github.com/Keller-EC/HyperVHound/internal/auth"
)

const (
	endpointMapperPort = "135"
	protocolTCP        = 7 // ncacn_ip_tcp
	rowsPerCall        = 100
	callTimeout        = 30 * time.Second
)

// Client is a WMI session on one host. It is not safe for concurrent use:
// go-msrpc can mix up the answers of parallel calls on one connection.
type Client struct {
	conn       dcerpc.Conn
	security   context.Context
	version    *dcom.COMVersion
	unknown    *dcom.IPID
	login      iwbemlevel1login.Level1LoginClient
	namespaces map[string]iwbemservices.ServicesClient
}

// callContext takes deadlines from the caller and the login state from the
// connection, because go-msrpc looks for that state in the context.
type callContext struct {
	context.Context
	security context.Context
}

func (c callContext) Value(key any) any {
	if v := c.security.Value(key); v != nil {
		return v
	}
	return c.Context.Value(key)
}

// Dial logs in to the host and activates its WMI service.
func Dial(ctx context.Context, host string, creds auth.Credentials, connectTimeout time.Duration) (*Client, error) {
	address := net.JoinHostPort(host, endpointMapperPort)
	// go-msrpc uses one timeout for connecting and for reading answers, so a
	// host that is down is detected with a separate short probe.
	probe, err := (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	_ = probe.Close()

	secure := []dcerpc.Option{dcerpc.WithSeal(), dcerpc.WithTargetName("host/" + host)}
	act, version, err := activate(callContext{ctx, creds.SecurityContext()}, address, secure)
	if err != nil {
		return nil, err
	}

	c := &Client{
		security:   creds.SecurityContext(),
		version:    version,
		unknown:    act.RemoteUnknown,
		namespaces: map[string]iwbemservices.ServicesClient{},
	}
	ctx = callContext{ctx, c.security}
	opts := append([]dcerpc.Option{dcerpc.WithTimeout(callTimeout)}, act.OXIDBindings.EndpointsByProtocol("ncacn_ip_tcp")...)
	c.conn, err = dcerpc.Dial(ctx, host, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: dynamic RPC port: %w", ErrUnreachable, err)
	}
	c.login, err = iwbemlevel1login.NewLevel1LoginClient(ctx, c.conn,
		append(secure, dcom.WithIPID(act.InterfaceData[0].IPID()))...)
	if err != nil {
		_ = c.conn.Close(ctx)
		return nil, fmt.Errorf("log in to WMI: %w", classifyLogin(err))
	}
	return c, nil
}

func activate(ctx context.Context, address string, secure []dcerpc.Option) (*iactivation.RemoteActivationResponse, *dcom.COMVersion, error) {
	conn, err := dcerpc.Dial(ctx, address, dcerpc.WithTimeout(callTimeout))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { _ = conn.Close(ctx) }()

	exporter, err := iobjectexporter.NewObjectExporterClient(ctx, conn, secure...)
	if err != nil {
		return nil, nil, fmt.Errorf("log in: %w", classifyLogin(err))
	}
	alive, err := exporter.ServerAlive2(ctx, &iobjectexporter.ServerAlive2Request{})
	if err != nil {
		return nil, nil, fmt.Errorf("query DCOM version: %w", classifyLogin(err))
	}
	// The security options are given only once per connection. With them
	// go-msrpc would start a new login here and lose the credentials, because
	// it does not copy them from the context. The sealed session is reused.
	client, err := iactivation.NewActivationClient(ctx, conn)
	if err != nil {
		return nil, nil, fmt.Errorf("bind DCOM activation: %w", classifyLogin(err))
	}
	act, err := client.RemoteActivation(ctx, &iactivation.RemoteActivationRequest{
		ORPCThis:                   &dcom.ORPCThis{Version: alive.COMVersion},
		ClassID:                    wmi.Level1LoginClassID.GUID(),
		IIDs:                       []*dcom.IID{iwbemlevel1login.Level1LoginIID},
		RequestedProtocolSequences: []uint16{protocolTCP},
	})
	if err == nil && act.HResult != 0 {
		err = hresult.FromCode(uint32(act.HResult))
	}
	if err != nil {
		return nil, nil, fmt.Errorf("activate WMI: %w", classify(err))
	}
	if len(act.InterfaceData) == 0 || act.InterfaceData[0] == nil {
		return nil, nil, errors.New("activate WMI: empty answer")
	}
	return act, alive.COMVersion, nil
}

// Close ends the session.
func (c *Client) Close(ctx context.Context) error {
	return c.conn.Close(callContext{ctx, c.security})
}

// Query runs a WQL query and returns all rows. Anything except SELECT is
// rejected before it reaches the host.
func (c *Client) Query(ctx context.Context, namespace, wql string) (rows []Object, err error) {
	if !strings.HasPrefix(wql, "SELECT ") {
		return nil, fmt.Errorf("only SELECT queries are allowed: %q", wql)
	}
	// The decoder works on data from the host, a malformed answer must not
	// stop the whole program.
	defer func() {
		if p := recover(); p != nil {
			rows, err = nil, fmt.Errorf("decode WMI answer: panic: %v", p)
		}
	}()

	ctx = callContext{ctx, c.security}
	services, err := c.open(ctx, namespace)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", namespace, classify(err))
	}
	rows, err = c.fetch(ctx, services, wql)
	if err != nil {
		return nil, classify(err)
	}
	return rows, nil
}

func (c *Client) this() *dcom.ORPCThis { return &dcom.ORPCThis{Version: c.version} }

func (c *Client) open(ctx context.Context, namespace string) (iwbemservices.ServicesClient, error) {
	if services, ok := c.namespaces[namespace]; ok {
		return services, nil
	}
	resp, err := c.login.NTLMLogin(ctx, &iwbemlevel1login.NTLMLoginRequest{
		This:            c.this(),
		NetworkResource: "//./" + strings.ReplaceAll(namespace, `\`, "/"),
	})
	if err != nil {
		return nil, err
	}
	services, err := iwbemservices.NewServicesClient(ctx, c.conn, dcom.WithIPID(resp.Namespace.InterfacePointer().IPID()))
	if err != nil {
		return nil, err
	}
	c.namespaces[namespace] = services
	return services, nil
}

func (c *Client) fetch(ctx context.Context, services iwbemservices.ServicesClient, wql string) ([]Object, error) {
	enum, err := services.ExecQuery(ctx, &iwbemservices.ExecQueryRequest{
		This:          c.this(),
		QueryLanguage: &oaut.String{Data: "WQL"},
		Query:         &oaut.String{Data: wql},
	})
	if err != nil {
		return nil, fmt.Errorf("run query: %w", err)
	}

	// go-msrpc decodes rows only from the "smart" enumerator, which has to be
	// requested from the ordinary one.
	unknown, err := iremunknown2.NewRemoteUnknown2Client(ctx, c.conn, dcom.WithIPID(c.unknown))
	if err != nil {
		return nil, fmt.Errorf("bind IRemUnknown2: %w", err)
	}
	qi, err := unknown.RemoteQueryInterface2(ctx, &iremunknown2.RemoteQueryInterface2Request{
		This: c.this(),
		IPID: enum.Enum.InterfacePointer().IPID().GUID(),
		IIDs: []*dcom.IID{iwbemfetchsmartenum.FetchSmartEnumIID},
	})
	if err != nil {
		return nil, fmt.Errorf("query IWbemFetchSmartEnum: %w", err)
	}
	if len(qi.Interface) == 0 || qi.Interface[0] == nil {
		return nil, errors.New("query IWbemFetchSmartEnum: empty answer")
	}
	fetcher, err := iwbemfetchsmartenum.NewFetchSmartEnumClient(ctx, c.conn, dcom.WithIPID(qi.Interface[0].IPID()))
	if err != nil {
		return nil, fmt.Errorf("bind IWbemFetchSmartEnum: %w", err)
	}
	smart, err := fetcher.GetSmartEnum(ctx, &iwbemfetchsmartenum.GetSmartEnumRequest{This: c.this()})
	if err != nil {
		return nil, fmt.Errorf("get smart enumerator: %w", err)
	}
	cursor, err := iwbemwcosmartenum.NewWCOSmartEnumClient(ctx, c.conn, dcom.WithIPID(smart.SmartEnum.InterfacePointer().IPID()))
	if err != nil {
		return nil, fmt.Errorf("bind IWbemWCOSmartEnum: %w", err)
	}

	var rows []Object
	// The host sends a class definition once and later refers to it.
	classes := map[string]*wmio.Class{}
	for {
		next, err := cursor.Next(ctx, &iwbemwcosmartenum.NextRequest{This: c.this(), Timeout: -1, Count: rowsPerCall})
		if err != nil {
			return nil, fmt.Errorf("read rows: %w", err)
		}
		if len(next.Buffer) == 0 {
			return rows, nil
		}
		array, err := wmi.UnmarshalObjectArrayWithClasses(next.Buffer, classes)
		if err != nil {
			return nil, fmt.Errorf("decode rows: %w", err)
		}
		for _, o := range array.Objects {
			rows = append(rows, Object(o.Object.Values()))
		}
	}
}
