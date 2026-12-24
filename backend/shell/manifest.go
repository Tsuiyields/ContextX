// Package shell generates sparse package manifests and knows the slot
// CLSIDs. The CLSID table MUST stay in sync with
// shell-extension/include/slots.h — manifest_test cross-checks both.
package shell

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
)

// SlotCLSID holds the pre-registered COM class GUID per slot (1-based).
// Keep identical to slots::kClsids in slots.h.
var SlotCLSIDs = [8]string{
	"71C87ACD-0649-4224-827E-7EE92D9D5B31",
	"999F6ED9-0BB6-4945-8DD2-85BDE179F1FC",
	"9591FEDE-30B1-48B7-B431-EFC9B6480C00",
	"8D3017ED-D4A1-40B0-A756-08197ABE0C95",
	"F4F936D4-23BE-46DA-B0C8-648B6034D168",
	"39F22CD1-86A1-4D85-8E8F-8AC762A1325A",
	"75D9139C-E7AF-48D8-8469-DF9655F14D5C",
	"FA6177E6-3985-42D4-9D1D-BF24C9303E22",
}

// ManifestOptions parameterises one package manifest. Exactly one of
// Slot (legacy pre-registered slot) or CLSID (dynamic per-program package)
// determines the COM class.
type ManifestOptions struct {
	ScopedClasses bool   // context-specific classes for new dynamic registrations
	Slot          int    // 1-based; picks CLSID + verb suffix (legacy)
	CLSID         string // dynamic program CLSID (braces form)
	Version       string // manifest Version (must increase per re-registration)
	DisplayName   string // package display name, e.g. "ContextX 1"
	PackageName   string // Identity Name, e.g. "ContextX.MenuExtension"
	Publisher     string // Identity Publisher, must match the signing cert
}

// GenerateManifest emits a sparse package manifest hosting exactly one
// command (shape verified live on Windows build 26300: one package per
// program gives an independent first-level menu row; single-package
// multi-verb gets auto-grouped into a flyout).
func GenerateManifest(o ManifestOptions) (string, error) {
	if o.Version == "" || o.PackageName == "" || o.Publisher == "" || o.DisplayName == "" {
		return "", fmt.Errorf("version, package name, publisher and display name are required")
	}
	var clsid string
	verb := "CtxMain"
	if o.CLSID != "" {
		// Manifest schema constrains CLSIDs to the bare pattern (no braces);
		// the config file keeps the braced form the DLL compares against.
		clsid = strings.Trim(strings.TrimSpace(o.CLSID), "{}")
		if !manifestGUID.MatchString(clsid) {
			return "", fmt.Errorf("invalid CLSID")
		}
	} else {
		if o.Slot < 1 || o.Slot > len(SlotCLSIDs) {
			return "", fmt.Errorf("slot %d out of range 1..%d", o.Slot, len(SlotCLSIDs))
		}
		clsid = SlotCLSIDs[o.Slot-1]
		verb = fmt.Sprintf("CtxSlot%d", o.Slot)
	}

	var menu, classes strings.Builder
	ids := [3]string{clsid, clsid, clsid}
	if o.ScopedClasses {
		if o.CLSID == "" || clsid[14] != '4' {
			return "", fmt.Errorf("scoped classes require a version 4 program CLSID")
		}
		// The DLL converts reserved c/d/e version nibbles back to the base v4 GUID.
		for i, ch := range "CDE" {
			ids[i] = clsid[:14] + string(ch) + clsid[15:]
		}
	}
	for i, itemType := range []string{"*", "Directory", `Directory\Background`} {
		fmt.Fprintf(&menu, `            <desktop5:ItemType Type="%s"><desktop5:Verb Id="%s%s" Clsid="%s" /></desktop5:ItemType>`+"\n", itemType, verb, []string{"", "Dir", "Bg"}[i], ids[i])
		if i == 0 || o.ScopedClasses {
			fmt.Fprintf(&classes, `              <com:Class Id="%s" Path="ContextMenu.dll" ThreadingModel="Both" />`+"\n", ids[i])
		}
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<Package
  xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"
  xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10"
  xmlns:rescap="http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities"
  xmlns:desktop4="http://schemas.microsoft.com/appx/manifest/desktop/windows10/4"
  xmlns:desktop5="http://schemas.microsoft.com/appx/manifest/desktop/windows10/5"
  xmlns:uap10="http://schemas.microsoft.com/appx/manifest/uap/windows10/10"
  xmlns:com="http://schemas.microsoft.com/appx/manifest/com/windows10"
  IgnorableNamespaces="uap rescap desktop4 desktop5 uap10 com">
  <Identity Name="%s" Publisher="%s" Version="%s" />
  <Properties>
    <DisplayName>%s</DisplayName>
    <PublisherDisplayName>ContextX</PublisherDisplayName>
    <Logo>Assets\logo150.png</Logo>
    <uap10:AllowExternalContent>true</uap10:AllowExternalContent>
  </Properties>
  <Dependencies>
    <TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.18950.0" MaxVersionTested="10.0.22621.0" />
  </Dependencies>
  <Capabilities>
    <rescap:Capability Name="runFullTrust" />
    <rescap:Capability Name="unvirtualizedResources" />
  </Capabilities>
  <Applications>
    <Application Id="ContextX.App" Executable="TestCommand.exe" uap10:TrustLevel="mediumIL" uap10:RuntimeBehavior="win32App">
      <uap:VisualElements DisplayName="%s" Description="ContextX menu package" BackgroundColor="transparent" Square150x150Logo="Assets\logo150.png" Square44x44Logo="Assets\logo44.png" AppListEntry="none">
      </uap:VisualElements>
      <Extensions>
        <desktop4:Extension Category="windows.fileExplorerContextMenus">
          <desktop4:FileExplorerContextMenus>
%s          </desktop4:FileExplorerContextMenus>
        </desktop4:Extension>
        <com:Extension Category="windows.comServer">
          <com:ComServer>
            <com:SurrogateServer DisplayName="ContextX Menu Host">
%s            </com:SurrogateServer>
          </com:ComServer>
        </com:Extension>
      </Extensions>
    </Application>
  </Applications>
</Package>
`,
		xmlText(o.PackageName), xmlText(o.Publisher), xmlText(o.Version),
		xmlText(o.DisplayName), xmlText(o.DisplayName), menu.String(), classes.String(),
	), nil
}

var manifestGUID = regexp.MustCompile(`(?i)^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
