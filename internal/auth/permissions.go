package auth

var rolePermissions = map[string][]string{
	RoleSuper: {
		PermServerControl,
		PermConfigEdit,
		PermBackupCreate,
		PermBackupRestore,
		PermModManage,
		PermPlayerControl,
		PermConsoleSend,
		PermPlatformManage,
		PermAuditView,
	},
	RoleOps: {
		PermServerControl,
		PermConfigEdit,
		PermBackupCreate,
		PermBackupRestore,
		PermModManage,
		PermPlayerControl,
		PermConsoleSend,
		PermAuditView,
	},
	RoleGame: {
		PermPlayerControl,
		PermConsoleSend,
	},
}

func PermissionsFor(role string) []string {
	permissions, ok := rolePermissions[role]
	if !ok {
		return nil
	}
	clone := make([]string, len(permissions))
	copy(clone, permissions)
	return clone
}

func HasPermission(permissions []string, required string) bool {
	for _, permission := range permissions {
		if permission == required {
			return true
		}
	}
	return false
}
