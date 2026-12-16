// Package sharecard draws the image LinkedIn, X and others show when someone shares a post.
// Cards are cached in storage under a key that changes when the post or its author's profile does.
package sharecard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

