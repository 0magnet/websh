//go:build js && wasm

package main

// The shell's filesystem is bottle's jsfs, the tree that programs run by
// proc.js also see, and jsfs.persist keeps it in IndexedDB. Files saved by
// earlier versions in their own database are imported once.

import (
	"errors"
	"os"
	"syscall/js"
	"time"

	"github.com/0magnet/afero"

	"github.com/0magnet/websh/shell"
	"github.com/0magnet/websh/web"
)

// pageFSDatabase is the IndexedDB database jsfs.persist saves the tree in.
const pageFSDatabase = "websh"

// legacyDatabase and legacyStore held one record per path before jsfs did.
const (
	legacyDatabase = "websh-fs"
	legacyStore    = "files"
)

// pageFS returns the filesystem the shell runs on, and whether it is saved
// across reloads. Without jsfs on the page it is a private in-memory one.
func pageFS() (afero.Fs, bool) {
	jsfs := js.Global().Get("jsfs")
	if !jsfs.Truthy() {
		vfs := afero.NewMemMapFs()
		seedOrWarn(vfs)
		return vfs, false
	}
	vfs := afero.NewOsFs()
	if web.PersistenceOff() {
		seedOrWarn(vfs)
		return vfs, false
	}
	result, err := awaitPromise(jsfs.Get("persist").Call("enable", pageFSDatabase))
	if err != nil {
		consoleError("persistence unavailable: " + err.Error())
		seedOrWarn(vfs)
		return vfs, false
	}
	if !result.Get("restored").Bool() && legacyImport(vfs) == 0 {
		seedOrWarn(vfs)
	}
	return vfs, true
}

// pageFSClear forgets the saved tree, so the next load starts fresh.
func pageFSClear() error {
	_, err := awaitPromise(js.Global().Get("jsfs").Get("persist").Call("clear"))
	return err
}

func seedOrWarn(vfs afero.Fs) {
	if err := shell.Seed(vfs); err != nil {
		consoleError("failed to seed filesystem: " + err.Error())
	}
}

func consoleError(msg string) {
	js.Global().Get("console").Call("error", msg)
}

// legacyImport copies the old database into vfs and deletes the old database
// once jsfs has saved the copy. It returns how many paths it restored.
func legacyImport(vfs afero.Fs) int {
	idb := js.Global().Get("indexedDB")
	if !idb.Truthy() {
		return 0
	}
	db, err := awaitReq(idb.Call("open", legacyDatabase))
	if err != nil {
		return 0
	}
	restored := 0
	if db.Get("objectStoreNames").Call("contains", legacyStore).Bool() {
		restored, err = legacyLoad(db, vfs)
	}
	db.Call("close")
	if err != nil {
		consoleError("could not read the files an older websh saved: " + err.Error())
		return restored
	}
	if restored > 0 {
		if _, err := awaitPromise(js.Global().Get("jsfs").Get("persist").Call("flush")); err != nil {
			consoleError("imported files not saved yet, keeping the old database: " + err.Error())
			return restored
		}
	}
	idb.Call("deleteDatabase", legacyDatabase)
	return restored
}

// legacyLoad restores every path of the old store into vfs.
func legacyLoad(db js.Value, vfs afero.Fs) (int, error) {
	st := db.Call("transaction", legacyStore, "readonly").Call("objectStore", legacyStore)
	keys, err := awaitReq(st.Call("getAllKeys"))
	if err != nil {
		return 0, err
	}
	vals, err := awaitReq(st.Call("getAll"))
	if err != nil {
		return 0, err
	}
	restored := 0
	for i := 0; i < keys.Get("length").Int(); i++ {
		path := keys.Index(i).String()
		val := vals.Index(i)
		mode := os.FileMode(val.Get("mode").Int() & 0o7777)
		if val.Get("isDir").Bool() {
			if vfs.MkdirAll(path, mode.Perm()) == nil {
				restored++
			}
			continue
		}
		arr := val.Get("data")
		data := make([]byte, arr.Get("length").Int())
		js.CopyBytesToGo(data, arr)
		if afero.WriteFile(vfs, path, data, mode.Perm()) != nil {
			continue
		}
		restored++
		mtime := time.UnixMilli(int64(val.Get("mtime").Float()))
		if err := vfs.Chtimes(path, mtime, mtime); err != nil {
			continue // the content is restored; only its timestamp is missing
		}
	}
	return restored, nil
}

// awaitReq blocks the calling goroutine until an IDBRequest settles.
func awaitReq(req js.Value) (js.Value, error) {
	done := make(chan error, 1)
	onOK := js.FuncOf(func(js.Value, []js.Value) any {
		done <- nil
		return nil
	})
	onErr := js.FuncOf(func(js.Value, []js.Value) any {
		done <- errors.New("indexeddb request failed")
		return nil
	})
	defer onOK.Release()
	defer onErr.Release()
	req.Set("onsuccess", onOK)
	req.Set("onerror", onErr)
	if err := <-done; err != nil {
		return js.Undefined(), err
	}
	return req.Get("result"), nil
}

// awaitPromise blocks the calling goroutine until a promise settles.
func awaitPromise(p js.Value) (js.Value, error) {
	type settled struct {
		v   js.Value
		err error
	}
	done := make(chan settled, 1)
	onOK := js.FuncOf(func(_ js.Value, args []js.Value) any {
		v := js.Undefined()
		if len(args) > 0 {
			v = args[0]
		}
		done <- settled{v: v}
		return nil
	})
	onErr := js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := "promise rejected"
		if len(args) > 0 && args[0].Truthy() {
			msg = args[0].Call("toString").String()
		}
		done <- settled{err: errors.New(msg)}
		return nil
	})
	defer onOK.Release()
	defer onErr.Release()
	p.Call("then", onOK, onErr)
	r := <-done
	return r.v, r.err
}
