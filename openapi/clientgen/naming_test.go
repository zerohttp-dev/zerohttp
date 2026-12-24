package clientgen

import "testing"

func TestGoExported(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"listUsers", "ListUsers"},
		{"createUser", "CreateUser"},
		{"getUsersById", "GetUsersByID"},
		{"deleteUsersById", "DeleteUsersByID"},
		{"user_id", "UserID"},
		{"created_at", "CreatedAt"},
		{"HTTPServer", "HTTPServer"},
		{"api_key", "APIKey"},
		{"api.User", "APIUser"},
		{"123abc", "N123abc"},
		{"", "Value"},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := GoExported(tt.in); got != tt.want {
				t.Fatalf("GoExported(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestGoLocal(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"ID", "id"},
		{"user_id", "userID"},
		{"get_users_by_id", "getUsersByID"},
		{"limit", "limit"},
		{"123abc", "v123abc"},
		{"type", "typeValue"},
		{"string", "stringValue"},
		{"range", "rangeValue"},
		{"", "value"},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := GoLocal(tt.in); got != tt.want {
				t.Fatalf("GoLocal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestValidPackageName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"api", true},
		{"usersapi", true},
		{"main", false},
		{"type", false},
		{"users-api", false},
		{"_", false},
		{"", false},
	}

	for _, tt := range tests {
		if got := validPackageName(tt.name); got != tt.want {
			t.Errorf("validPackageName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
