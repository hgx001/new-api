package apoul

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

type mediaBundle struct {
	Images []mediaItem
	Videos []mediaItem
	Audios []mediaItem
	Files  []mediaItem
	Links  []mediaItem
}

func (b *mediaBundle) hasReference() bool {
	if b == nil {
		return false
	}
	if len(b.Videos)+len(b.Audios)+len(b.Files)+len(b.Links) > 0 {
		return true
	}
	for _, item := range b.Images {
		if item.Role == roleReferenceImage {
			return true
		}
	}
	return false
}

func collectMedia(req relaycommon.TaskSubmitReq) (*mediaBundle, error) {
	bundle := &mediaBundle{}
	media := append([]relaycommon.TaskMedia(nil), req.Media...)
	if len(media) == 0 && req.Metadata != nil {
		var raw any
		if raw = req.Metadata["media"]; raw == nil {
			if input, ok := req.Metadata["input"].(map[string]interface{}); ok {
				raw = input["media"]
			}
		}
		if raw != nil {
			encoded, err := common.Marshal(raw)
			if err != nil {
				return nil, err
			}
			if err := common.Unmarshal(encoded, &media); err != nil {
				return nil, fmt.Errorf("metadata.media is malformed: %w", err)
			}
		}
	}
	for _, item := range media {
		raw := strings.TrimSpace(item.URL)
		if raw == "" {
			return nil, fmt.Errorf("media url is required")
		}
		switch strings.ToLower(strings.TrimSpace(item.Type)) {
		case "image", roleReferenceImage:
			bundle.Images = append(bundle.Images, mediaItem{URL: raw, Role: roleReferenceImage})
		case roleFirstFrame:
			bundle.Images = append(bundle.Images, mediaItem{URL: raw, Role: roleFirstFrame})
		case roleLastFrame:
			bundle.Images = append(bundle.Images, mediaItem{URL: raw, Role: roleLastFrame})
		case "video", roleReferenceVideo:
			bundle.Videos = append(bundle.Videos, mediaItem{URL: raw, Role: roleReferenceVideo})
		case "audio", roleReferenceAudio:
			bundle.Audios = append(bundle.Audios, mediaItem{URL: raw, Role: roleReferenceAudio})
		case roleFile:
			bundle.Files = append(bundle.Files, mediaItem{URL: raw, Role: roleFile})
		case roleLink:
			bundle.Links = append(bundle.Links, mediaItem{URL: raw, Role: roleLink})
		default:
			return nil, fmt.Errorf("media type %q is unsupported", item.Type)
		}
	}
	legacy := req.Images
	if len(legacy) == 0 && strings.TrimSpace(req.Image) != "" {
		legacy = []string{req.Image}
	}
	if len(legacy) == 0 && strings.TrimSpace(req.InputReference) != "" {
		legacy = []string{req.InputReference}
	}
	if len(media) == 0 {
		for _, raw := range legacy {
			if raw = strings.TrimSpace(raw); raw != "" {
				bundle.Images = append(bundle.Images, mediaItem{URL: raw, Role: roleFirstFrame})
			}
		}
	}
	for _, raw := range req.Videos {
		if raw = strings.TrimSpace(raw); raw != "" {
			bundle.Videos = append(bundle.Videos, mediaItem{URL: raw, Role: roleReferenceVideo})
		}
	}
	if raw := strings.TrimSpace(req.Video); raw != "" {
		bundle.Videos = append(bundle.Videos, mediaItem{URL: raw, Role: roleReferenceVideo})
	}
	for _, raw := range req.Audios {
		if raw = strings.TrimSpace(raw); raw != "" {
			bundle.Audios = append(bundle.Audios, mediaItem{URL: raw, Role: roleReferenceAudio})
		}
	}
	if raw := strings.TrimSpace(req.Audio); raw != "" {
		bundle.Audios = append(bundle.Audios, mediaItem{URL: raw, Role: roleReferenceAudio})
	}
	if len(bundle.Images) > 10 {
		return nil, fmt.Errorf("at most 10 reference images are accepted")
	}
	if len(bundle.Videos) > 5 {
		return nil, fmt.Errorf("at most 5 reference videos are accepted")
	}
	if len(bundle.Audios) > 5 {
		return nil, fmt.Errorf("at most 5 reference audios are accepted")
	}
	if len(bundle.Files) > 1 {
		return nil, fmt.Errorf("at most one file_url is accepted")
	}
	if len(bundle.Links) > 1 {
		return nil, fmt.Errorf("at most one link_url is accepted")
	}
	if len(bundle.Files) > 0 && len(bundle.Links) > 0 {
		return nil, fmt.Errorf("file_url and link_url cannot both be provided")
	}
	first, last, refs := 0, 0, 0
	for _, item := range bundle.Images {
		switch item.Role {
		case roleFirstFrame:
			first++
		case roleLastFrame:
			last++
		case roleReferenceImage:
			refs++
		}
	}
	if first > 1 || last > 1 {
		return nil, fmt.Errorf("at most one first_frame and one last_frame are accepted")
	}
	if first+last > 0 && (refs > 0 || len(bundle.Videos)+len(bundle.Audios)+len(bundle.Files)+len(bundle.Links) > 0) {
		return nil, fmt.Errorf("first_frame / last_frame cannot be mixed with reference media")
	}
	if len(bundle.Audios) > 0 && len(bundle.Images) == 0 && len(bundle.Videos) == 0 {
		return nil, fmt.Errorf("reference audio requires an image or video")
	}
	return bundle, nil
}
