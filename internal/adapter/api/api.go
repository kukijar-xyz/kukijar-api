// Package api serves the REST API. Only Bearer tokens authenticate API requests; cookies are ignored.
// The contract is api/openapi.yaml.
package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
	"github.com/orkhan-huseyn/kukijar/internal/feature/discover"
	"github.com/orkhan-huseyn/kukijar/internal/feature/drafts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/feed"
	"github.com/orkhan-huseyn/kukijar/internal/feature/follows"
	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/feature/roadmaps"
	"github.com/orkhan-huseyn/kukijar/internal/feature/saves"
	"github.com/orkhan-huseyn/kukijar/internal/feature/sharecard"
