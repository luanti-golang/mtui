package web

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"io"
	"mtui/types"
	"mtui/types/command"
	"net/http"
	"os"
	"path"
	"strconv"

	"github.com/gorilla/mux"
)

const (
	// an uncompressed 64x64 rgba image needs a bit more than 16 kB
	maxSkinSize  = 1024 * 20
	maxSkinSlots = 6
)

var errInvalidSkinSlot = fmt.Errorf("invalid skin slot, expected a number from 1 to %d", maxSkinSlots)

// getPlayerSkinName returns the skinsdb name of the skin in the given slot.
// The "." separator is needed to assign the skin to the proper player,
// "_" is a valid character in playernames
func getPlayerSkinName(playername string, skin_id int) string {
	return fmt.Sprintf("player.%s.%d", playername, skin_id)
}

// getLegacyPlayerSkinName returns the previously used, ambiguous skin name
func getLegacyPlayerSkinName(playername string, skin_id int) string {
	return fmt.Sprintf("player_%s_%d", playername, skin_id)
}

func getSkinFile(worlddir, skin_name string) string {
	return path.Join(worlddir, "worldmods", "skinsdb", "textures", skin_name+".png")
}

// readPlayerSkin reads the skin in the given slot, with a fallback to the legacy filename
func readPlayerSkin(worlddir, playername string, skin_id int) ([]byte, error) {
	b, err := os.ReadFile(getSkinFile(worlddir, getPlayerSkinName(playername, skin_id)))
	if errors.Is(err, os.ErrNotExist) {
		return os.ReadFile(getSkinFile(worlddir, getLegacyPlayerSkinName(playername, skin_id)))
	}
	return b, err
}

// readSelectedSkin reads the skin that is selected ingame.
// skinsdb only migrates a selected legacy name on startup, the file might already be renamed
func readSelectedSkin(worlddir, playername, skin_name string) ([]byte, error) {
	for skin_id := 1; skin_id <= maxSkinSlots; skin_id++ {
		if skin_name == getLegacyPlayerSkinName(playername, skin_id) {
			return readPlayerSkin(worlddir, playername, skin_id)
		}
	}
	return os.ReadFile(getSkinFile(worlddir, skin_name))
}

func parseSkinSlot(r *http.Request) (int, error) {
	skin_id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || skin_id < 1 || skin_id > maxSkinSlots {
		return 0, errInvalidSkinSlot
	}
	return skin_id, nil
}

// validateSkin checks if the data is a png with supported dimensions
func validateSkin(data []byte) error {
	// check the dimensions first, before decoding the whole image
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid png file: %v", err)
	}
	if cfg.Width != 64 || (cfg.Height != 32 && cfg.Height != 64) {
		return fmt.Errorf("invalid skin size: %dx%d, expected 64x32 or 64x64", cfg.Width, cfg.Height)
	}
	_, err = png.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid png file: %v", err)
	}
	return nil
}

func (a *Api) GetSkin(w http.ResponseWriter, r *http.Request, claims *types.Claims) {
	skin_id, err := parseSkinSlot(r)
	if err != nil {
		SendError(w, http.StatusBadRequest, err)
		return
	}

	b, err := readPlayerSkin(a.app.WorldDir, claims.Username, skin_id)
	if errors.Is(err, os.ErrNotExist) {
		// empty slot
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		SendError(w, 500, err)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Write(b)
}

func (a *Api) SetSkin(w http.ResponseWriter, r *http.Request, claims *types.Claims) {
	skin_id, err := parseSkinSlot(r)
	if err != nil {
		SendError(w, http.StatusBadRequest, err)
		return
	}

	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSkinSize))
	if err != nil {
		var size_err *http.MaxBytesError
		if errors.As(err, &size_err) {
			SendError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("file size > %d bytes", maxSkinSize))
			return
		}
		SendError(w, 500, err)
		return
	}

	err = validateSkin(b)
	if err != nil {
		SendError(w, http.StatusBadRequest, err)
		return
	}

	// write file to filesystem
	skin_name := getPlayerSkinName(claims.Username, skin_id)
	err = os.WriteFile(getSkinFile(a.app.WorldDir, skin_name), b, 0666)
	if err != nil {
		SendError(w, 500, err)
		return
	}

	// the new file replaces the one with the legacy name
	err = os.Remove(getSkinFile(a.app.WorldDir, getLegacyPlayerSkinName(claims.Username, skin_id)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		SendError(w, 500, err)
		return
	}

	// update ingame skin with base64-encoded png
	err = a.app.Bridge.SendCommand(command.COMMAND_SKINS_SET_PNG, &command.SkinsSetPNGRequest{
		Playername: claims.Username,
		SkinName:   skin_name,
		PNG:        base64.StdEncoding.EncodeToString(b),
	})
	if err != nil {
		SendError(w, 500, err)
		return
	}

	// create log entry
	a.app.CreateUILogEntry(&types.Log{
		Username: claims.Username,
		Event:    "skin",
		Message:  fmt.Sprintf("User '%s' uploaded a new skin in slot %d with %d bytes", claims.Username, skin_id, len(b)),
	}, r)

	SendJson(w, true)
}

func (a *Api) RemoveSkin(w http.ResponseWriter, r *http.Request, claims *types.Claims) {
	skin_id, err := parseSkinSlot(r)
	if err != nil {
		SendError(w, http.StatusBadRequest, err)
		return
	}

	// remove both files, otherwise the legacy one would reappear
	removed := false
	for _, skin_name := range []string{
		getPlayerSkinName(claims.Username, skin_id),
		getLegacyPlayerSkinName(claims.Username, skin_id),
	} {
		err = os.Remove(getSkinFile(a.app.WorldDir, skin_name))
		if err == nil {
			removed = true
		} else if !errors.Is(err, os.ErrNotExist) {
			SendError(w, 500, err)
			return
		}
	}
	if !removed {
		SendError(w, http.StatusNotFound, fmt.Errorf("no skin in slot %d", skin_id))
		return
	}

	// create log entry
	a.app.CreateUILogEntry(&types.Log{
		Username: claims.Username,
		Event:    "skin",
		Message:  fmt.Sprintf("User '%s' removed the skin in slot %d", claims.Username, skin_id),
	}, r)

	SendJson(w, true)
}
