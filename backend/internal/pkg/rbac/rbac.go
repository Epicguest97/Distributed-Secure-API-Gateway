package rbac

// Authorize checks if client roles and scopes satisfy the route requirements.
// Returns true if authorized, false otherwise.
func Authorize(clientRoles, requiredRoles []string, clientScopes, requiredScopes []string) bool {
	// 1. Evaluate Roles (if route has role constraints)
	if len(requiredRoles) > 0 {
		roleMatched := false
		for _, reqRole := range requiredRoles {
			for _, clientRole := range clientRoles {
				if reqRole == clientRole {
					roleMatched = true
					break
				}
			}
			if roleMatched {
				break
			}
		}
		if !roleMatched {
			return false
		}
	}

	// 2. Evaluate Scopes (if route has scope constraints)
	if len(requiredScopes) > 0 {
		scopeMatched := false
		for _, reqScope := range requiredScopes {
			for _, clientScope := range clientScopes {
				if reqScope == clientScope {
					scopeMatched = true
					break
				}
			}
			if scopeMatched {
				break
			}
		}
		if !scopeMatched {
			return false
		}
	}

	return true
}
