package main

import (
	version "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_version"
	scope "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope"
)

func versionScopeFixture(required, optional []string) *version.ApplicationScopeDeclarations {
	plain := func(names []string) []*version.ApplicationScopeDeclaration {
		items := make([]*version.ApplicationScopeDeclaration, 0, len(names))
		for _, name := range names {
			items = append(items, &version.ApplicationScopeDeclaration{Declaration: &version.ApplicationScopeDeclaration_ScopeName{ScopeName: name}})
		}
		return items
	}
	return &version.ApplicationScopeDeclarations{Required: plain(required), Optional: plain(optional)}
}

func scriptScopeFixture(resourceID, versionID string) *version.ApplicationScopeDeclaration {
	return &version.ApplicationScopeDeclaration{Declaration: &version.ApplicationScopeDeclaration_Script{
		Script: &version.ApplicationScriptScopeDeclaration{
			ScopeName: "script." + resourceID, VersionId: versionID,
			ResourceRef: &scope.ResourceRef{Resource: &scope.ResourceRef_ScriptResource{ScriptResource: &scope.ScriptResourceRef{ResourceId: resourceID}}},
		},
	}}
}

func versionScopeJSONFixture(required, optional []string) map[string]any {
	plain := func(names []string) []map[string]string {
		items := make([]map[string]string, 0, len(names))
		for _, name := range names {
			items = append(items, map[string]string{"scopeName": name})
		}
		return items
	}
	return map[string]any{"required": plain(required), "optional": plain(optional)}
}
