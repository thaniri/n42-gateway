/*
Copyright 2026 The N42 Gateway Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package tracker

import (
	"testing"

	"github.com/stretchr/testify/assert"

	convtypes "github.com/n42-gateway/n42-gateway/pkg/converters/types"
)

func TestGetLinks(t *testing.T) {
	tr := NewTracker()
	tr.TrackNames(convtypes.ResourceIngress, "default/app", convtypes.ResourceHABackend, "default_app_8080")
	tr.TrackNames(convtypes.ResourceService, "default/app", convtypes.ResourceHABackend, "default_app_8080")
	tr.TrackNames(convtypes.ResourceIngress, "default/app", convtypes.ResourceHAHostname, "app.local")
	tr.TrackNames(convtypes.ResourceIngress, "default/other", convtypes.ResourceHAHostname, "app.local")

	assert.Equal(t, []convtypes.TrackingRef{
		{Context: convtypes.ResourceIngress, UniqueName: "default/app"},
		{Context: convtypes.ResourceService, UniqueName: "default/app"},
	}, tr.GetLinks(convtypes.ResourceHABackend, "default_app_8080"))
	assert.Empty(t, tr.GetLinks(convtypes.ResourceHABackend, "missing"))
}
