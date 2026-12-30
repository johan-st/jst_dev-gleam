package access

import (
	"slices"
	"strings"

	"scion"

	"jst_dev/server/access/api"
)

// Choice describes one action. Only these server-owned scope templates can
// be selected. A missing scope means that column has no separate checkbox.
type Choice struct{ Label, Action, User, Admin, Delegate string }

// Service groups acting choices in the role editor.
type Service struct {
	Name, Note string
	Choices    []Choice
}

// Services is the common catalog for the UI, templates and authorization.
func Services() []Service {
	return []Service{
		{"Blog", "Published posts stay public. Drafts and revisions use the article owner. Changing published text also requires Publish.", []Choice{
			{"Create drafts", api.Create, "article.{subject}.*", "article.*", "article.*"},
			{"Read drafts and history", api.ArticleRead, "article.{subject}.*", "article.*", "article.*"},
			{"Edit articles", api.Edit, "article.{subject}.*", "article.*", "article.*"},
			{"Publish or unpublish", api.Publish, "", "article.*", "article.*"},
			{"Delete articles", api.Delete, "", "article.*", "article.*"},
		}},
		{"Games", "Hnefatafl checks invitations, seats and turns on each room. Closing a reported game or revoking links grants no seat.", []Choice{
			{"Start games and invite members", api.GameCreate, "game.hnefatafl.*", "", "game.hnefatafl.*"},
			{"Join games and reply to invitations", api.GameJoin, "game.hnefatafl.*", "", "game.hnefatafl.*"},
			{"View games, invitations and replays", api.GameLive, "game.hnefatafl.*", "", "game.hnefatafl.*"},
			{"Move on your turn", api.GameMove, "game.hnefatafl.*", "", "game.hnefatafl.*"},
			{"Request or reply to a rematch", api.GameRematch, "game.hnefatafl.*", "", "game.hnefatafl.*"},
			{"Use a spectator link", api.GameWatch, "game.hnefatafl.*", "", "game.hnefatafl.*"},
			{"Close a reported game", api.GameClose, "", "game.hnefatafl.*", "game.hnefatafl.*"},
			{"Revoke links and pending invitations", api.GameRevoke, "", "game.hnefatafl.*", "game.hnefatafl.*"},
		}},
		{"URLs", "Use covers your own links. Manage covers links from every owner. Only a moderator can lift a moderation hold.", []Choice{
			{"Create links", api.URLCreate, "url.{subject}.*", "url.*", "url.*"},
			{"View link details", api.URLRead, "url.{subject}.*", "url.*", "url.*"},
			{"Edit destinations", api.URLEdit, "url.{subject}.*", "url.*", "url.*"},
			{"Disable links", api.URLDisable, "url.{subject}.*", "url.*", "url.*"},
			{"Restore links", api.URLRestore, "url.{subject}.*", "url.*", "url.*"},
			{"Delete links", api.URLDelete, "url.{subject}.*", "url.*", "url.*"},
		}},
		{"Chat", "Reading and sending require current room membership. Moderation is limited to reported items and does not open private history.", []Choice{
			{"Request a chat", api.ChatRequest, "chat.request.{subject}.*", "", "chat.request.*"},
			{"Read joined rooms", api.ChatRead, "chat.room.*", "", "chat.room.*"},
			{"Send to joined rooms", api.ChatSend, "chat.room.*", "", "chat.room.*"},
			{"Hide reported messages", api.ChatHide, "", "chat.room.*", "chat.room.*"},
			{"Answer waiting requests", api.ChatRespond, "", "chat.room.*", "chat.room.*"},
			{"Close joined rooms or moderate reports", api.ChatClose, "chat.room.{subject}.*", "chat.room.*", "chat.room.*"},
		}},
		{"Account", "Profile access includes your notification settings. Reading and editing are both required for personal delivery tests and settings. Assigning a role or inviting someone also requires delegation over the rights being granted.", []Choice{
			{"View profile", api.ProfileRead, "profile.{subject}", "", "profile.*"},
			{"Edit profile", api.ProfileEdit, "profile.{subject}", "", "profile.*"},
			{"Change password", api.ProfilePassword, "profile.{subject}", "", "profile.*"},
			{"View people and access", api.UserRead, "", "user.*", "user.*"},
			{"Assign or remove roles", api.ManageUsers, "", "user.*", "user.*"},
			{"Invite people", api.Invite, "", "invitation.*", "invitation.*"},
			{"Revoke invitations", api.RevokeInvite, "", "invitation.*", "invitation.*"},
			{"View role templates", api.RoleRead, "", "role.*", "role.*"},
			{"Create role templates", api.ManageRoles, "", "role.*", "role.*"},
			{"Delete unused roles", api.RoleDelete, "", "role.*", "role.*"},
		}},
		{"Notifications", "The contact form targets one inbox. Guest submissions follow a separate public policy.", []Choice{
			{"Send a notification", api.Notify, "notification.contact", "", "notification.contact"},
			{"Pause or resume the inbox", api.ConfigureNotifications, "", "notification.contact", "notification.contact"},
		}},
		{"Phos", "Operator access only. Includes the dashboard, trace details and live streams.", []Choice{
			{"View traces", api.ViewPhos, "", "phos.*", "phos.*"},
		}},
	}
}

var choices = func() map[string]Choice {
	out := map[string]Choice{}
	for _, service := range Services() {
		for _, c := range service.Choices {
			out[c.Action] = c
		}
	}
	return out
}()

// Catalog lists the supported permissions in canonical order.
func Catalog() []string {
	keys := make([]string, 0, len(choices))
	for name := range choices {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	return keys
}

func scopeFor(pattern, subject string) scion.Scope {
	path := strings.Split(strings.TrimSuffix(pattern, ".*"), ".")
	for i, part := range path {
		if part == "{subject}" {
			path[i] = subject
		}
	}
	return scion.Scope{Path: path, Subtree: strings.HasSuffix(pattern, ".*")}
}

func (c Choice) acting(wide bool) string {
	if c.User == "" || wide {
		return c.Admin
	}
	return c.User
}

const defaultRole = "User"

func presets() map[string]api.Role {
	user := api.Role{Name: defaultRole}
	for _, key := range Catalog() {
		if choices[key].User != "" {
			user.Act = append(user.Act, key)
		}
	}
	return map[string]api.Role{defaultRole: user}
}

// The bootstrap identity receives direct grants from the offline root.
// These are never a reusable role, even for an operator who can delegate.
func bootstrapGrants() api.Role {
	grants := api.Role{Act: Catalog(), Delegate: Catalog()}
	for _, key := range grants.Act {
		if c := choices[key]; c.User != "" && c.Admin != "" {
			grants.Wide = append(grants.Wide, key)
		}
	}
	return grants
}

type grantPart struct {
	scope         scion.Scope
	act, delegate []string
}

// Partition before signing. Combining unequal scopes would widen authority.
// Keep delegation independent even when an acting scope happens to match.
func parts(role api.Role, id string) []grantPart {
	var result []grantPart
	for kind, keys := range [][]string{role.Act, role.Delegate} {
		groups := map[string]int{}
		for _, p := range keys {
			c := choices[p]
			pattern := c.acting(slices.Contains(role.Wide, p))
			if kind == 1 {
				pattern = c.Delegate
			}
			i, ok := groups[pattern]
			if !ok {
				i = len(result)
				groups[pattern] = i
				result = append(result, grantPart{scope: scopeFor(pattern, id)})
			}
			if kind == 1 {
				result[i].delegate = append(result[i].delegate, p)
			} else {
				result[i].act = append(result[i].act, p)
			}
		}
	}
	return result
}

func validRole(r api.Role) bool {
	if len(r.Act)+len(r.Delegate) == 0 {
		return false
	}
	for _, keys := range [][]string{r.Act, r.Wide, r.Delegate} {
		slices.Sort(keys)
		for i, key := range keys {
			if _, ok := choices[key]; !ok || i > 0 && keys[i-1] == key {
				return false
			}
		}
	}
	for _, p := range r.Wide {
		if !slices.Contains(r.Act, p) || choices[p].User == "" || choices[p].Admin == "" {
			return false
		}
	}
	return true
}
