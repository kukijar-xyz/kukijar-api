// Package dbtest gives service tests a migrated Postgres schema of their own.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
