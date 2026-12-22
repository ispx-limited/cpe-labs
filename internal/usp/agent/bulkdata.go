package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/ispx-limited/cpe-labs/internal/bulkdata"
	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// Bulk Data Collection (TR-157 Annex A, Device.BulkData.) delivered over
// USP. A controller creates a Device.BulkData.Profile.{i}. row naming a
// parameter set, an interval and an encoding, and the agent pushes every
// report as the Push! event on that profile (TR-181 2.13, Protocol
// USPEventNotif), which the controller receives through an ordinary Event
// subscription. This is the TR-369 mechanism for "these forty parameters
// every sixty seconds": a ValueChange on a byte counter is a notification
// storm, and a Periodic subscription carries no values at all.
//
// The agent mounts the object and delivers the event. Reading profiles,
// collecting, scheduling and retaining failed reports are package
// bulkdata's, shared with the HTTP transport a TR-069 device uses.
const (
	BulkDataPath        = "Device.BulkData."
	BulkDataProfilePath = "Device.BulkData.Profile."
	// BulkDataPushEvent is the event name, reported against the profile
	// instance's path, so an Event subscription on
	// "Device.BulkData.Profile.*.Push!" covers every profile.
	BulkDataPushEvent = "Push!"
)

// EnsureBulkData mounts Device.BulkData. when the profile has not declared
// it: the capability parameters a controller surveys before it configures
// anything, and the Profile table it then writes to.
//
// A profile should not have to declare any of this for the same reason it
// does not declare Device.LocalAgent: it is what being a TR-369 agent with
// bulk data support means, not what makes a vendor's device distinctive.
func EnsureBulkData(tree *paramtree.Tree) error {
	if _, err := tree.Children(BulkDataProfilePath); err == nil {
		return nil // the profile already declares it
	}
	if _, err := tree.Children(BulkDataPath); err != nil {
		if err := tree.Mount(strings.TrimSuffix(BulkDataPath, "."), paramtree.NewBranch()); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		name     string
		typ      paramtree.Type
		value    string
		writable bool
	}{
		{"Enable", paramtree.TypeBoolean, "true", true},
		{"Status", paramtree.TypeString, "Enabled", false},
		{"MinReportingInterval", paramtree.TypeUnsignedInt, "1", false},
		{"Protocols", paramtree.TypeString, bulkdata.ProtocolUSP, false},
		{"EncodingTypes", paramtree.TypeString, bulkdata.EncodingJSON, false},
		{"ParameterWildCardSupported", paramtree.TypeBoolean, "true", false},
		{"MaxNumberOfProfiles", paramtree.TypeInt, "-1", false},
		{"MaxNumberOfParameterReferences", paramtree.TypeInt, "-1", false},
		{"ProfileNumberOfEntries", paramtree.TypeUnsignedInt, "0", false},
	} {
		if _, err := tree.Get(BulkDataPath + p.name); err == nil {
			continue
		}
		if err := tree.Mount(BulkDataPath+p.name, paramtree.NewLeaf(paramtree.Value{
			Type: p.typ, Raw: p.value, Writable: p.writable,
		})); err != nil {
			return err
		}
	}

	// Parameter.{i}. is a table inside every Profile instance, so it is
	// declared on the template node rather than by path.
	parameter := paramtree.NewBranch()
	for _, name := range []string{"Name", "Reference"} {
		if err := parameter.Attach(name, paramtree.NewLeaf(paramtree.Value{
			Type: paramtree.TypeString, Writable: true,
		})); err != nil {
			return err
		}
	}

	jsonEncoding := paramtree.NewBranch()
	for _, p := range []struct{ name, value string }{
		{"ReportFormat", bulkdata.FormatObjectHierarchy},
		{"ReportTimestamp", bulkdata.TimestampUnixEpoch},
	} {
		if err := jsonEncoding.Attach(p.name, paramtree.NewLeaf(paramtree.Value{
			Type: paramtree.TypeString, Raw: p.value, Writable: true,
		})); err != nil {
			return err
		}
	}

	// The full TR-181 Profile.{i}. parameter set of the USP flavour, for
	// the reason the Subscription table carries its full set: a controller
	// marks what it sends as required, and one missing leaf fails the
	// whole Add.
	profile := paramtree.NewBranch()
	for _, p := range []struct {
		name     string
		typ      paramtree.Type
		value    string
		writable bool
	}{
		{"Enable", paramtree.TypeBoolean, "false", true},
		{"Alias", paramtree.TypeString, "", true},
		{"Name", paramtree.TypeString, "", true},
		{"Controller", paramtree.TypeString, "", false},
		{"NumberOfRetainedFailedReports", paramtree.TypeInt, "0", true},
		{"Protocol", paramtree.TypeString, "", true},
		{"EncodingType", paramtree.TypeString, "", true},
		{"ReportingInterval", paramtree.TypeUnsignedInt, "86400", true},
		{"TimeReference", paramtree.TypeDateTime, "0001-01-01T00:00:00Z", true},
		{"ParameterNumberOfEntries", paramtree.TypeUnsignedInt, "0", false},
	} {
		if err := profile.Attach(p.name, paramtree.NewLeaf(paramtree.Value{
			Type: p.typ, Raw: p.value, Writable: p.writable,
		})); err != nil {
			return err
		}
	}
	if err := profile.Attach("JSONEncoding", jsonEncoding); err != nil {
		return err
	}
	if err := profile.Attach("Parameter", paramtree.NewTable(parameter)); err != nil {
		return err
	}

	parent := strings.TrimSuffix(BulkDataProfilePath, ".")
	if err := tree.Mount(parent, paramtree.NewBranch()); err != nil {
		return err
	}
	return tree.AddTable(parent, profile)
}

// PushBulkData is the USP Sender for a bulkdata.Scheduler: it delivers a
// report document as the Push! event on its profile, to every Event
// subscription that covers it. A report no subscription takes has not been
// delivered, so the scheduler retains it.
func (r *Runner) PushBulkData(_ context.Context, p *bulkdata.Profile, doc []byte) error {
	delivered, err := r.deliverEvent(p.Path, BulkDataPushEvent, map[string]string{"Data": string(doc)})
	if err != nil {
		return err
	}
	if delivered == 0 {
		return fmt.Errorf("no Event subscription covers %s%s", p.Path, BulkDataPushEvent)
	}
	return nil
}
