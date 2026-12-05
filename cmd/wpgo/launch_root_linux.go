//go:build linux

package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// imageUser is the account of the Docker image (docker/Dockerfile: adduser -u 10001 wpgo).
const imageUser = "wpgo"

// dropRoot runs before `pursae launch` starts the server in the container. The image runs as wpgo
// (uid 10001), but a platform volume is often mounted owned by root (Fly.io, Railway, Render disks),
// where wpgo cannot create its directories. Such a deployment starts the container as root
// (docker/Dockerfile built with --build-arg PURSAE_USER=root, or the platform's own switch, like
// Railway's RAILWAY_RUN_UID=0); the launcher then gives the data directory to wpgo and continues as
// wpgo, so the server never runs as root. Not root, or no wpgo account: nothing to do.
func dropRoot(dataDir string) error {
	if os.Getuid() != 0 {
		return nil
	}
	uid, gid, ok := lookupImageUser()
	if !ok {
		return nil
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("launch: data directory %s: %w", dataDir, err)
	}
	if err := chownTree(dataDir, uid, gid); err != nil {
		return fmt.Errorf("launch: give %s to %s: %w", dataDir, imageUser, err)
	}
	if err := setIDs(uid, gid); err != nil {
		return err
	}
	_ = os.Setenv("HOME", dataDir)
	fmt.Fprintf(os.Stderr, "pursae: started as root; %s now belongs to %s, continuing as %s (uid %d)\n", dataDir, imageUser, imageUser, uid)
	return nil
}

// dropPrivileges is dropRoot without touching the data directory, for every other command in a container
// started as root (`docker exec … pursae <command>`, the image's HEALTHCHECK): they run as wpgo too, so
// nothing they write in /data belongs to root. Not root, or no wpgo account: nothing to do.
func dropPrivileges() error {
	if os.Getuid() != 0 {
		return nil
	}
	uid, gid, ok := lookupImageUser()
	if !ok {
		return nil
	}
	return setIDs(uid, gid)
}

// setIDs switches the process to uid:gid for good. Supplementary groups first, then the group, then the
// user: after Setuid the rest is not allowed. Go applies these to every thread (Go 1.16+).
func setIDs(uid, gid int) error {
	if err := syscall.Setgroups([]int{gid}); err != nil {
		return fmt.Errorf("drop root: setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("drop root: setgid: %w", err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("drop root: setuid: %w", err)
	}
	if os.Getuid() != uid || os.Geteuid() != uid || os.Getgid() != gid || os.Getegid() != gid {
		return fmt.Errorf("drop root: still running as uid %d gid %d", os.Geteuid(), os.Getegid())
	}
	return nil
}

// lookupImageUser is wpgo's uid and gid from the image's /etc/passwd.
func lookupImageUser() (uid, gid int, ok bool) {
	u, err := user.Lookup(imageUser)
	if err != nil {
		return 0, 0, false
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil || uid == 0 {
		return 0, 0, false
	}
	return uid, gid, true
}

// chownTree gives every entry under dir not owned by uid:gid to uid:gid. The walk and the changes go
// through an os.Root of dir, so no path can leave it: symbolic links are changed themselves (Lchown) and
// never followed, and a link or rename swapped in during the walk cannot point a change outside the
// volume. Entries already owned correctly are only stat'ed, so a restart costs one walk of the volume.
func chownTree(dir string, uid, gid int) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == uid && int(st.Gid) == gid {
			return nil
		}
		return root.Lchown(path, uid, gid)
	})
}
