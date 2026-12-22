// Package bulkdata is the device side of TR-157 Annex A Bulk Data
// Collection: it reads the Profile.{i}. rows of a device's BulkData object,
// collects each profile's parameters on its schedule into a JSON report,
// and hands the report to the transport the profile names.
//
// The report is the same document whichever way it travels. A TR-069
// device POSTs it to a collector over HTTP (Protocol "HTTP"); a TR-369
// agent carries it as the Data argument of the profile's Push! event
// (Protocol "USPEventNotif"). So the profile reading, collection, encoding,
// scheduling and retention of failed reports live here once, and a
// transport is only a Sender. The HTTP sender is in this package; the USP
// one belongs to the agent, which owns the subscriptions an event goes
// out on.
package bulkdata
