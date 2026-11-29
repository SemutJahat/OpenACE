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
		"eac188c346c3470a1fdb4b11e162fd17f5ba565263694af6339241444b3cc786", // before shell-neutral commands
		"4a8ace254e0120c883cc8af79572bb1294da0d6584abe67ca1155555538f9108", // before the English translation
	},
	// title-narration before Gemini TTS: no script/narration.json.
	"title-narration": {
		"e1612b678d8ddf19688e36d24e67fe6b122b6515c6231fd6f1ff689a3a3fcbdb",
		"c1878b6870a3d1a09007523cde36f35bb5e17b21897e506728b98b49bd6f97b6", // before shell-neutral commands
		"84a510b116caeac16dba0221aa0951d9a0e281df5061e6d8172c642283a5ec73", // before the English translation
	},
	// carousel-design: earlier versions.
	"carousel-design": {
		"dde530915830882d816c5a68eb8062333c904a2f8fc3221855ee02835bc13732", // ddccbe8
		"43d976cb1d6e8a01053284d1733238690739e06c8f0bb1a6e8d76b83d94a4129", // 3d03f1c
		"cc1a3321ca1337dbb1037e9b449de19f0b6fa46e7ce99452388cdff8456e7c89", // before shell-neutral commands
		"e6ca9876efdc4d244934518c4bfc9523ce34fc21db3f5a738c81d15c1d8a9117", // before the English translation
	},
	// character-sheet: earlier versions.
	"character-sheet": {
		"43ebcf52b1207dc69f707c1fd20a335e956de11c91b2eed1d337c39a9dc754fe", // ddccbe8
		"a49900ca0bf856289d8d50d3efc8a3e917aafeea06b270b77798935f79468731", // 3d03f1c
		"5774d66f2942fbd38221d9172e05202571729ffbc351045f1cc66294f3737921", // before shell-neutral commands
		"51e9c66e05ae6b11289b5ac88f9e657a845114cd9ffd0e7ca475c228ac4be1f1", // before the English translation
	},
	// content-blueprint before Plan 5 (be1ae26, same text as ddccbe8):
	// no fetch/transcribe steps, and it forbade copying a reference's script.
	// 3d03f1c is the first version.
	"content-blueprint": {
		"b0fc5a0ecb2d1e31189f85be14dba687676d73d36ce1701a75e672c382ef297f", // ddccbe8, be1ae26
		"e9589d7efd9b1649e1aadbc7a32384db424ae2ade110217791db4208157f79d7", // 3d03f1c
		"a592a826d228ab1abbaeec30372855455f815bc3f50d9ac5345df97b58cadca5", // before shell-neutral commands
		"dfa1384e58d8e5d71d1514e37e26ce250f06380dba0a8864da0500a5815e88c1", // before the English translation
		"60fb7fb281296b4956e617fc701068df355e0a069f59298a2c2025372f9f972e", // before the Video tools page
	},
	// copywriting-format: the first version (5e53257).
	"copywriting-format": {
		"be002a71237cd546fa379acaf44a09b30e61745120d5414d42fc33711b4e5851", // 5e53257
		"11538bcfd7faa2fdac3326ecbe0455e7352618c57c9334a3b3664d28ef911f2e", // before shell-neutral commands
		"19e155826a1b579845b25d5fa16a10e1d9c2993b6a3ef5e1e6cc47a800f1fb13", // before the English translation
		"c78c73d37b3db4d21e67331c0db1d870c4ee18db5c341a64d1c7cf1d2c3db883", // before the Video tools page
	},
	// narration-tts: earlier versions.
	"narration-tts": {
		"a990ed8d839d98044fc1b2970843d5ab56552d09649035c82008e6bd6b55024c", // ddccbe8
		"b52ef77dabd7ac40144b2fcfbff3e911acde0b94c649ee313409b8d47b382178", // 3d03f1c
		"a915ad18d6a09e66b8ce20f27989c6962a4908b31669890a99120ef973f56c09", // before judul-ke-video: no brief/voice.txt, storyboard-only narration
		"e10c46d1fff0a2d44bc3598e4f11079f533f7d01ea834e58757bbbef2911c606", // before Gemini TTS: MP3-only, no narration.json, 2 minute limit
		"ed6163dfec5805946772e3491d0b334f9cd9e768c03f388d67dd6458ab2ee251", // before free audio length
		"7408bec2055dc0256f8ed7cbd18f74c801151a378914e585233230e03ef14d72", // before shell-neutral commands
		"42868d1480744ad3f7deb59e000a6f9e8783211d8f8a4f5db4f4db6dd90f6719", // before the English translation
		"fb3ae253bfb462044de19406bcd8a4e56cc734174ba33f2f0703f272572e408e", // before ElevenLabs was removed: MP3 for ElevenLabs voices
	},
	// platform-specs before Plan 7: no Facebook Reels row.
	"platform-specs": {
		"f1f6efad5419b85953bd6c5e79e331213acd262c9d8ea0d7e0c803f63bf1c49a", // 0f39e1f
		"33f8779bc9c62a6a9c6ec58d69b6abc3dc1ac50041b94c67c90b72340959be26", // before shell-neutral commands
		"9d1803f2cc918181b7f4420d7fc2cc5454ae0a91dfa88038032d7fdcdb5fe167", // before the English translation
	},
	// remotion-composition: earlier versions.
	"remotion-composition": {
		"3475e5da985e4208778ec99f29d3e562644f69c60fcb876888cf3b87e7f01ee1", // f0340a4
		"a7b485201b2ba4ee52bf23e0269eaadd69a18d4146bae04e836216a0225aeaff", // 45d3d53
		"e79861f90ebb41590312021dbcce69dad88a42c000ed9c8a58575f8dbe229404", // before Gemini TTS: audio example is narration.mp3 only
		"9a6f9bdd911034aa19e1107c0ef78adde02965397c2e78d669b8acf380bed9f9", // before shell-neutral commands
		"849e862d2f90fbccd313a33a294628e6a072fa3fdf34bf89d6011a138823d17c", // before the English translation
	},
	// review-rubric before Plan 6: approve/revise/reject with six criteria.
	"review-rubric": {
		"d9250e1f0ebf59bb54374f1d7b49591e7b682cd8b41489e6c0665d29cd1b440a", // 22e37a7
		"b3938b96f55e87aa70b585fede6b3b596854bee6a57b2b865c264e4d9c393791", // before free audio length
		"a45e2a2568b37743ca86db445bcf3e109e63386bb80b40d6a807f7ff38a256c9", // before shell-neutral commands
		"3ae5b61e318f3bf12f76295db25dc569a2e4d6c780ab36dbd4528e49d498bbe1", // before the English translation
	},
	// visual-style: earlier versions.
	"visual-style": {
		"61b184114aff27183bff5f5ea43ccb6d45567bdb7c552e79e2d7807622c350be", // ddccbe8
		"0bd9da140aaf68fc5d0ce5baa496f17aeeafd9b01ed7560c4ed41210e7634381", // 3d03f1c
		"3ba50a57e31ca6cbf64639a00b64b6cb7e8848ec3f7e157e5b778c07573bd724", // before shell-neutral commands
		"630dfb823e96f653084233f88d9008f706c4ddeb2273d2065ae494e44c0c8a8b", // before the English translation
	},
	// visual-style-analysis: earlier versions.
	"visual-style-analysis": {
		"80b0f310edcc0138f4a8699456d32fa96ddbba5b80299d7f26b8398c6e462c03", // 5e53257
		"43a230130a5a64de5d4ec8d3d6b658844755215dcef69b2b4b80eb85d555aef3", // 0ec1c5a
		"6c09390de1674ad55998d16efc18dc801d55aaa2968aa97649f547e7607ab79b", // 87084ae
		"8796cd05a1a325f332d0cc105962e7baaf1441157c021548ec08114f2bd026f9", // 1d484a9
		"3af98f5faa7ec12ceda88a82e6a7e0eb61510724d9d09c34e0c9346694e95d5e", // before shell-neutral commands
		"6dc4d33880c8bbde9dc5c36647eea02959b834b29b34a10f1f9296bb2c07fd38", // before the English translation
		"a22f2c28f3d56a7ec6e98d9233cd216133d19cd40350c3f3b07cf80df2787cbb", // before the Video tools page
		"027deb8f756389449b61229898b5e3964265e73d356eec663d3c829d1390c7a7", // before the reference breakdown
	},
	// content-planning before shell-neutral commands.
	"content-planning": {
		"ca336cebeb3c2e26ef3855ae7b0da775a211c2a028053f73b1ee403c9de68823", // before shell-neutral commands
		"1c7955a432c9e70b146bdc8c38fc4801f3a8044a90903ea3955e9c8913982f97", // before the English translation
	},
	// export-package before shell-neutral commands.
	"export-package": {
		"2e293042bc307c449308eae20d6b36f7676e315a053b87df8d64583f1c0a20f0", // before shell-neutral commands
		"15b192cccd6c7c45dfcee62719f97132f024ea1aa91b8be44baaeb83268c2b5e", // before the English translation
	},
	// research-sources before shell-neutral commands.
	"research-sources": {
		"bfc33e7aaf5c4553094e694b69db5d55aed51f88c75155bc60e5a8fd6f3220db", // before shell-neutral commands
		"c9fbac3c5262750447a48e9b5d92df605ef389b1329daadb618256a3c4a6f75f", // before the English translation
	},
	// script-short-explainer before shell-neutral commands.
	"script-short-explainer": {
		"c732ef5f88bb6150c28287cb1cce2fa01711171e448a849de2da63af776430c6", // before shell-neutral commands
		"1b3d94e3dc0e0955f27675047302a6dc3c85e3556163831caec1c605e20a6b83", // before the English translation
	},
	// script-short-story before shell-neutral commands.
	"script-short-story": {
		"b2067e5fdb023c8d0669ed0103514d496d8c09bc357a2d6b0fd8addb2dea10fc", // before shell-neutral commands
		"aa67183174e56542f210c6ef5a476a8a52036138ce13b249bb0cd05c1fd24048", // before the English translation
	},
	// storyboard-format before shell-neutral commands.
	"storyboard-format": {
		"15c5af186594d89f3afbd2fd03e88d8f086d2cef3af5f06cf4e582937284f5f6", // before shell-neutral commands
		"f9df57be3464db3dcf4f3ae78155e312dfc3bef97787c2eb2b1d1f9d34e92d08", // before the English translation
	},
	// storyboard-timing before shell-neutral commands.
	"storyboard-timing": {
		"77e61b476b2f2dea071972fdad20cb4fb1a3722c04dadee89705b9a44324e174", // before shell-neutral commands
		"bf658621e2ce0acfd7d74f1ac67d56c96008871795ec4d4f53b5aa4cb6570204", // before the English translation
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
