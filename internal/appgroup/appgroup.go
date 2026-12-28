// Package appgroup names the app group that an Apple bundle's signature grants.
package appgroup

import "strings"

// ProvisionedKey is the Info.plist entry in which AltStore and SideStore, which sign an app again with the user's team, list the app groups they registered for it: each group the app's signature asked for, with the team's identifier after a dot.
const ProvisionedKey = "ALTAppGroups"

// Resolve returns the app group to open for configured, the group nsgo build wrote into Info.plist: the provisioned group that is configured or configured with a team's identifier after it, else configured. A build signed for the App Store or with a provisioning profile has no provisioned groups.
func Resolve(configured string, provisioned []string) string {
	for _, group := range provisioned {
		if group == configured || strings.HasPrefix(group, configured+".") && !strings.Contains(group[len(configured)+1:], ".") {
			return group
		}
	}
	return configured
}
