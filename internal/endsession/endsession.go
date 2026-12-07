// Package endsession tells the app when the Windows session ends (log off, shut down,
// restart), so it can stop the toys before Windows ends the process. A GUI process gets
// no console events for these, only WM_QUERYENDSESSION / WM_ENDSESSION on a top-level
// window, so a hidden one is created. On other systems Watch does nothing: there the
// session end arrives as SIGTERM or SIGHUP.
package endsession
