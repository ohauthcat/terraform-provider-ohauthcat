// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The same rules the API applies to android_apps.
const (
	maxAndroidApps       = 20
	maxAndroidPackageLen = 255
	androidOriginPrefix  = "android:apk-key-hash:"
)

var (
	androidPackageRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	apkKeyHashRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

// androidAppProblem describes what is wrong with one android_apps member.
func androidAppProblem(app map[string]string) string {
	name, hash := app["package_name"], app["apk_key_hash"]
	if len(name) > maxAndroidPackageLen || !androidPackageRe.MatchString(name) {
		return fmt.Sprintf("package_name %q is not an Android application ID (e.g. com.example.app)", name)
	}
	if !apkKeyHashRe.MatchString(hash) {
		return fmt.Sprintf("apk_key_hash %q must be the base64url (no padding) SHA-256 of the signing certificate: 43 characters", hash)
	}
	return ""
}

// checkAndroidApps enforces the limit and requires every apk_key_hash to be
// listed in native_app_origins, as the API does.
func checkAndroidApps(plan map[string]attr.Value) error {
	apps, ok := plan["android_apps"].(types.Set)
	if !ok || !isSet(apps) {
		return nil
	}
	if len(apps.Elements()) > maxAndroidApps {
		return fmt.Errorf("android_apps: at most %d entries", maxAndroidApps)
	}
	origins := map[string]bool{}
	if set, ok := plan["native_app_origins"].(types.Set); ok && isSet(set) {
		for _, o := range strElems(set.Elements()) {
			origins[o] = true
		}
	}
	for _, app := range objElems(apps.Elements(), []string{"package_name", "apk_key_hash"}) {
		if problem := androidAppProblem(app); problem != "" {
			return fmt.Errorf("android_apps: %s", problem)
		}
		if !origins[androidOriginPrefix+app["apk_key_hash"]] {
			return fmt.Errorf("android_apps: add %q to native_app_origins for %s", androidOriginPrefix+app["apk_key_hash"], app["package_name"])
		}
	}
	return nil
}
