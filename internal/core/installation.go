// SPDX-License-Identifier: Apache-2.0
package core

type SessionPolicy struct {
	HTTPHours       int `json:"httpHours"`
	ProtectedHours  int `json:"protectedHours"`
	RememberedHours int `json:"rememberedHours"`
}

func (p SessionPolicy) Valid() bool {
	return p.HTTPHours >= 1 && p.HTTPHours <= 8 && p.ProtectedHours >= 1 && p.ProtectedHours <= 168 && p.RememberedHours >= 24 && p.RememberedHours <= 720
}
