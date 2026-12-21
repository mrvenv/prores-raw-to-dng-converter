package cdng

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"rawconv/internal/mov"
)

// MetadataFile is the file next to the frames that keeps the tags of the clip
// they were made from.
const MetadataFile = "metadata.json"

// Tags that name the camera and program, as a QuickTime clip has them. Without
// the camera, DaVinci Resolve may show ProRes RAW in the wrong gamma.
const (
	tagMake    = "com.apple.proapps.manufacturer"
	tagModel   = "com.apple.proapps.modelname"
	tagEncoder = "encoder"
)

// movieTagPrefixes start the tags that describe the shot. The others describe
// the file they were read from.
var movieTagPrefixes = []string{"com.apple.", "com.panasonic.", "org.smpte."}

// numberTagPrefix starts the tags whose values cameras store as numbers.
const numberTagPrefix = "com.apple.proapps.exif.{Exif}."

// tags are those of the clip the frames were made from or, if nothing is left
// of them, what the first frame says.
func (c *Clip) tags() map[string]string {
	if tags := sourceTags(filepath.Join(c.dir, MetadataFile)); len(tags) > 0 {
		return tags
	}
	tags := map[string]string{}
	for tag, value := range map[string]string{tagMake: c.first.Make, tagModel: c.first.Model, tagEncoder: c.first.Software} {
		if value != "" {
			tags[tag] = value
		}
	}
	return tags
}

// sourceTags reads the tags from path. Tags are optional: a missing file, or
// another program's of the same name, must not stop a conversion.
func sourceTags(path string) map[string]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var file struct {
		FormatTags map[string]string `json:"format_tags"`
	}
	if json.Unmarshal(b, &file) != nil {
		return nil
	}
	return file.FormatTags
}

// movieMetadata is what a movie of a clip with these tags says about the shot.
func movieMetadata(tags map[string]string) []mov.Metadata {
	var out []mov.Metadata
	for _, key := range slices.Sorted(maps.Keys(tags)) {
		value := tags[key]
		describesShot := slices.ContainsFunc(movieTagPrefixes, func(prefix string) bool { return strings.HasPrefix(key, prefix) })
		if value == "" || !describesShot { // binary values are read as empty
			continue
		}
		if number, err := strconv.ParseFloat(value, 32); err == nil && strings.HasPrefix(key, numberTagPrefix) {
			out = append(out, mov.NumberMetadata(key, number))
			continue
		}
		out = append(out, mov.TextMetadata(key, value))
	}
	return out
}
