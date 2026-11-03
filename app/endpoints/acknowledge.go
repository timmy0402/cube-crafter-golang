package endpoints

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
)

const maxInteractionBodySize = 1 << 20 // 1 MiB

// PostAcknowledgement validates Discord interaction requests and replies to PING
// interactions with the required PONG response. publicKey is the application's
// Ed25519 public key from the Discord Developer Portal, encoded as hexadecimal.
func PostAcknowledgement(publicKey string) http.HandlerFunc {
	key, keyErr := hex.DecodeString(publicKey)

	return func(w http.ResponseWriter, r *http.Request) {
		if keyErr != nil || len(key) != ed25519.PublicKeySize {
			http.Error(w, "Discord public key is not configured", http.StatusInternalServerError)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxInteractionBodySize))
		if err != nil {
			http.Error(w, "request body is too large or unreadable", http.StatusBadRequest)
			return
		}

		signature, err := hex.DecodeString(r.Header.Get("X-Signature-Ed25519"))
		if err != nil || len(signature) != ed25519.SignatureSize {
			http.Error(w, "invalid request signature", http.StatusUnauthorized)
			return
		}

		timestamp := r.Header.Get("X-Signature-Timestamp")
		message := make([]byte, 0, len(timestamp)+len(body))
		message = append(message, timestamp...)
		message = append(message, body...)
		if timestamp == "" || !ed25519.Verify(ed25519.PublicKey(key), message, signature) {
			http.Error(w, "invalid request signature", http.StatusUnauthorized)
			return
		}

		var interaction struct {
			Type int `json:"type"`
		}
		if err := json.Unmarshal(body, &interaction); err != nil {
			http.Error(w, "invalid interaction payload", http.StatusBadRequest)
			return
		}

		if interaction.Type != 1 { // Discord PING
			http.Error(w, "unsupported interaction type", http.StatusBadRequest)
			return
		}

		w.WriteHeader(http.StatusOK)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("User-Agent", "DiscordBot (https://github.com/timmy0402/cube-crafter, 1.0.0)")
		_ = json.NewEncoder(w).Encode(struct {
			Type int `json:"type"`
		}{Type: 1}) // Discord PONG
	}
}
