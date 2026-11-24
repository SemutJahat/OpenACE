package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// oldBuiltinSkills are the SHA-256 sums of earlier versions of built-in
// SKILL.md files, by skill name. An on-disk SKILL.md byte-equal to one of
// them was never edited by the owner, and Open replaces it with the
// current embedded version; anything else is the owner's and is kept.
// When a built-in SKILL.md changes, add the sum of the version it replaces.
var oldBuiltinSkills = map[string][]string{
	// motion-animation before Gemini TTS: audio example is narration.mp3 only.
	"motion-animation": {
		"aac62dc448b8bc7acf8eb0a38935cfd260b6dd45d0fec96f187a3f707f79ee1c",
	},
	// title-narration before Gemini TTS: no script/narration.json.
	"title-narration": {
		"e1612b678d8ddf19688e36d24e67fe6b122b6515c6231fd6f1ff689a3a3fcbdb",
	},
	// carousel-design: earlier versions.
	"carousel-design": {
		"dde530915830882d816c5a68eb8062333c904a2f8fc3221855ee02835bc13732", // ddccbe8
		"43d976cb1d6e8a01053284d1733238690739e06c8f0bb1a6e8d76b83d94a4129", // 3d03f1c
	},
	// character-sheet: earlier versions.
	"character-sheet": {
		"43ebcf52b1207dc69f707c1fd20a335e956de11c91b2eed1d337c39a9dc754fe", // ddccbe8
		"a49900ca0bf856289d8d50d3efc8a3e917aafeea06b270b77798935f79468731", // 3d03f1c
	},
	// content-blueprint before Plan 5 (be1ae26, same text as ddccbe8):
	// no fetch/transcribe steps, and it forbade copying a reference's script.
	// 3d03f1c is the first version.
	"content-blueprint": {
		"b0fc5a0ecb2d1e31189f85be14dba687676d73d36ce1701a75e672c382ef297f", // ddccbe8, be1ae26
		"e9589d7efd9b1649e1aadbc7a32384db424ae2ade110217791db4208157f79d7", // 3d03f1c
	},
	// copywriting-format: the first version (5e53257).
	"copywriting-format": {
		"be002a71237cd546fa379acaf44a09b30e61745120d5414d42fc33711b4e5851", // 5e53257
	},
	// narration-tts: earlier versions.
	"narration-tts": {
		"a990ed8d839d98044fc1b2970843d5ab56552d09649035c82008e6bd6b55024c", // ddccbe8
		"b52ef77dabd7ac40144b2fcfbff3e911acde0b94c649ee313409b8d47b382178", // 3d03f1c
		"a915ad18d6a09e66b8ce20f27989c6962a4908b31669890a99120ef973f56c09", // before judul-ke-video: no brief/voice.txt, storyboard-only narration
		"e10c46d1fff0a2d44bc3598e4f11079f533f7d01ea834e58757bbbef2911c606", // before Gemini TTS: MP3-only, no narration.json, 2 minute limit
		"ed6163dfec5805946772e3491d0b334f9cd9e768c03f388d67dd6458ab2ee251", // before free audio length
	},
	// platform-specs before Plan 7: no Facebook Reels row.
	"platform-specs": {
		"f1f6efad5419b85953bd6c5e79e331213acd262c9d8ea0d7e0c803f63bf1c49a", // 0f39e1f
	},
	// remotion-composition: earlier versions.
	"remotion-composition": {
		"3475e5da985e4208778ec99f29d3e562644f69c60fcb876888cf3b87e7f01ee1", // f0340a4
		"a7b485201b2ba4ee52bf23e0269eaadd69a18d4146bae04e836216a0225aeaff", // 45d3d53
		"e79861f90ebb41590312021dbcce69dad88a42c000ed9c8a58575f8dbe229404", // before Gemini TTS: audio example is narration.mp3 only
	},
	// review-rubric before Plan 6: approve/revise/reject with six criteria.
	"review-rubric": {
		"d9250e1f0ebf59bb54374f1d7b49591e7b682cd8b41489e6c0665d29cd1b440a", // 22e37a7
		"b3938b96f55e87aa70b585fede6b3b596854bee6a57b2b865c264e4d9c393791", // before free audio length
	},
	// visual-style: earlier versions.
	"visual-style": {
		"61b184114aff27183bff5f5ea43ccb6d45567bdb7c552e79e2d7807622c350be", // ddccbe8
		"0bd9da140aaf68fc5d0ce5baa496f17aeeafd9b01ed7560c4ed41210e7634381", // 3d03f1c
	},
	// visual-style-analysis: earlier versions.
	"visual-style-analysis": {
		"80b0f310edcc0138f4a8699456d32fa96ddbba5b80299d7f26b8398c6e462c03", // 5e53257
		"43a230130a5a64de5d4ec8d3d6b658844755215dcef69b2b4b80eb85d555aef3", // 0ec1c5a
		"6c09390de1674ad55998d16efc18dc801d55aaa2968aa97649f547e7607ab79b", // 87084ae
		"8796cd05a1a325f332d0cc105962e7baaf1441157c021548ec08114f2bd026f9", // 1d484a9
	},
}

// upgradeBuiltin replaces root/name/SKILL.md with the embedded version
// when it is a regular file equal to a known old version. A symlink or
// any other content is left alone.
func (l *Library) upgradeBuiltin(name string) error {
	sums := oldBuiltinSkills[name]
	if len(sums) == 0 {
		return nil
	}
	md := filepath.Join(l.root, name, skillFile)
	fi, err := os.Lstat(md)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return nil
	}
	b, err := os.ReadFile(md)
	if err != nil {
		return err
	}
	if !slices.Contains(sums, sha256Hex(b)) {
		return nil
	}
	emb, ok := builtinSkillMD(name)
	if !ok {
		return nil
	}
	return writeAtomic(md, emb)
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
