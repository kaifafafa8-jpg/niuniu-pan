// Package media derives object-storage locations from ids; the database stores no paths.
package media

import "strconv"

// AvatarURL is the public avatar of a KOL, or nil when none was uploaded yet.
func AvatarURL(staticHost string, kolID uint64, avatarKey *string) *string {
	if avatarKey == nil {
		return nil
	}
	u := "https://" + staticHost + "/kols/" + strconv.FormatUint(kolID, 10) + "/" + *avatarKey + ".webp"
	return &u
}
