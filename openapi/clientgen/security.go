package clientgen

import (
	"fmt"
	"sort"
	"strconv"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

type securityConstant struct {
	Name  string
	Value string
	Doc   string
}

type goSecurityScheme struct {
	Name   string
	Scopes []string
}

// buildSecurityConstants exports security scheme names and OAuth2 or OpenID
// Connect scopes as package constants.
func buildSecurityConstants(api *apiIR, names map[string]string) []securityConstant {
	schemes := make(map[string]bool)
	scopes := make(map[string]map[string]bool)

	addScope := func(scheme, scope string) {
		if scope == "" {
			return
		}
		if scopes[scheme] == nil {
			scopes[scheme] = make(map[string]bool)
		}
		scopes[scheme][scope] = true
	}

	for name, scheme := range api.SecuritySchemes {
		schemes[name] = true
		if scheme == nil || scheme.Flows == nil {
			continue
		}
		for _, flow := range []*openapi.OAuthFlow{
			scheme.Flows.Implicit,
			scheme.Flows.Password,
			scheme.Flows.ClientCredentials,
			scheme.Flows.AuthorizationCode,
		} {
			if flow == nil {
				continue
			}
			for scope := range flow.Scopes {
				addScope(name, scope)
			}
		}
	}
	for _, operation := range api.Operations {
		for _, requirement := range operation.Security {
			for name, required := range requirement {
				schemes[name] = true
				for _, scope := range required {
					addScope(name, scope)
				}
			}
		}
	}

	schemeNames := make([]string, 0, len(schemes))
	for name := range schemes {
		schemeNames = append(schemeNames, name)
	}
	sort.Strings(schemeNames)

	constants := make([]securityConstant, 0, len(schemes))
	for _, name := range schemeNames {
		constName := uniqueSecurityName("Security"+exportedOr(name, "Scheme"), names)
		constants = append(constants, securityConstant{
			Name:  constName,
			Value: name,
			Doc:   fmt.Sprintf("%s is the %q security scheme.", constName, name),
		})
	}

	scopeSchemes := make([]string, 0, len(scopes))
	for name := range scopes {
		scopeSchemes = append(scopeSchemes, name)
	}
	sort.Strings(scopeSchemes)
	for _, scheme := range scopeSchemes {
		scopeNames := make([]string, 0, len(scopes[scheme]))
		for scope := range scopes[scheme] {
			scopeNames = append(scopeNames, scope)
		}
		sort.Strings(scopeNames)
		for _, scope := range scopeNames {
			constName := uniqueSecurityName(
				"Scope"+exportedOr(scheme, "Scheme")+exportedOr(scope, "Scope"),
				names,
			)
			constants = append(constants, securityConstant{
				Name:  constName,
				Value: scope,
				Doc: fmt.Sprintf(
					"%s is the %q scope for the %q security scheme.",
					constName, scope, scheme,
				),
			})
		}
	}
	return constants
}

func uniqueSecurityName(base string, names map[string]string) string {
	name := base
	for i := 2; names[name] != ""; i++ {
		name = base + strconv.Itoa(i)
	}
	if names != nil {
		names[name] = "security constant"
	}
	return name
}

func exportedOr(value, fallback string) string {
	if exported := GoExported(value); exported != "" {
		return exported
	}
	return fallback
}
