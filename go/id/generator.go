// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package id

import (
	"github.com/google/uuid"
)

func init() {
	uuid.EnableRandPool()
}

func Next() string {
	return uuid.NewString()
}
