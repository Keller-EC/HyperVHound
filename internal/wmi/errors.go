package wmi

import (
	"errors"
	"fmt"

	"github.com/oiweiwei/go-msrpc/msrpc/erref/hresult"
	"github.com/oiweiwei/go-msrpc/msrpc/erref/win32"
	wmierr "github.com/oiweiwei/go-msrpc/msrpc/erref/wmi"
)

var (
	// ErrUnreachable means that a TCP connection could not be opened.
	ErrUnreachable = errors.New("host is unreachable")
	// ErrLoginFailed means that the host did not accept the account at all.
	ErrLoginFailed = errors.New("login failed")
	// ErrLoginRefused means that the password may be right, but this host
	// does not let the account in, for example because it is disabled. Unlike
	// ErrLoginFailed it says nothing about other hosts.
	ErrLoginRefused = errors.New("login refused")
	// ErrAccessDenied means that the login worked, but the account may not
	// use WMI or the requested namespace.
	ErrAccessDenied = errors.New("access denied")
	// ErrNamespaceNotFound means that the namespace does not exist.
	ErrNamespaceNotFound = errors.New("WMI namespace not found")
	// ErrClassNotFound means that this Windows version has no such class.
	ErrClassNotFound = errors.New("WMI class not found")
)

const (
	codeAccessDenied      = 0x00000005 // ERROR_ACCESS_DENIED
	codeLogonFailure      = 0x0000052E // ERROR_LOGON_FAILURE
	codeSecurityPackage   = 0x00000721 // RPC_S_SEC_PKG_ERROR
	codeCOMAccessDenied   = 0x80070005 // E_ACCESSDENIED
	codeWMIAccessDenied   = 0x80041003 // WBEM_E_ACCESS_DENIED
	codeInvalidNamespace  = 0x8004100E // WBEM_E_INVALID_NAMESPACE
	codeInvalidClass      = 0x80041010 // WBEM_E_INVALID_CLASS
	codeSECLogonDenied    = 0x8009030C // SEC_E_LOGON_DENIED
	codeStatusLogonFailed = 0xC000006D // STATUS_LOGON_FAILURE
)

func errorCode(err error) (uint32, bool) {
	var (
		w *win32.Error
		h *hresult.Error
		m *wmierr.Error
	)
	switch {
	case errors.As(err, &m):
		return m.Code, true
	case errors.As(err, &h):
		return h.Code, true
	case errors.As(err, &w):
		return w.Code, true
	}
	return 0, false
}

// classify adds a sentinel error for the codes that callers handle.
func classify(err error) error {
	code, ok := errorCode(err)
	if !ok {
		return err
	}
	var kind error
	switch code {
	case codeAccessDenied, codeCOMAccessDenied, codeWMIAccessDenied:
		kind = ErrAccessDenied
	case codeInvalidNamespace:
		kind = ErrNamespaceNotFound
	case codeInvalidClass:
		kind = ErrClassNotFound
	default:
		return err
	}
	return fmt.Errorf("%w: %w", kind, err)
}

// classifyLogin is used while the connection is being authenticated. A
// rejected account shows up there as a plain "access denied" too.
func classifyLogin(err error) error {
	switch code, _ := errorCode(err); code {
	case codeAccessDenied, codeLogonFailure, codeSECLogonDenied, codeStatusLogonFailed:
		return fmt.Errorf("%w: %w", ErrLoginFailed, err)
	case codeSecurityPackage:
		return fmt.Errorf("%w: %w", ErrLoginRefused, err)
	}
	return err
}
