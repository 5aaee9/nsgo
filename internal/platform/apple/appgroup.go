//go:build darwin

package apple

import (
	"fmt"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/appgroup"
)

// InfoAppGroup returns the app group the main bundle's Info.plist names under key, as the signature grants it (appgroup.Resolve), or "" when it names none.
func InfoAppGroup(key string) string {
	info := func(key string) objc.ID {
		return objc.ID(Class("NSBundle")).Send(Sel("mainBundle")).Send(Sel("objectForInfoDictionaryKey:"), NSString(key))
	}
	group := GoString(info(key))
	if group == "" {
		return ""
	}
	var provisioned []string
	if list := info(appgroup.ProvisionedKey); list != 0 && objc.Send[bool](list, Sel("isKindOfClass:"), objc.ID(Class("NSArray"))) {
		for i := range objc.Send[uint](list, Sel("count")) {
			provisioned = append(provisioned, GoString(list.Send(Sel("objectAtIndex:"), i)))
		}
	}
	return appgroup.Resolve(group, provisioned)
}

// AppGroupContainer returns the shared container granted by the bundle's
// signature. Call on the main thread, as other bundle startup work does.
func AppGroupContainer(group string) (string, error) {
	manager := objc.ID(Class("NSFileManager")).Send(Sel("defaultManager"))
	url := manager.Send(Sel("containerURLForSecurityApplicationGroupIdentifier:"), NSString(group))
	path := GoString(url.Send(Sel("path")))
	if path == "" {
		return "", fmt.Errorf("nsgo: the app cannot reach the container of its app group %s: its signature must grant the group", group)
	}
	return path, nil
}
