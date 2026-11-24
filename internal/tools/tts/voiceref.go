package tts

import "strings"

// Provider is the speech service behind a voice.
type Provider string

const (
	ProviderElevenLabs Provider = "elevenlabs"
	ProviderGemini     Provider = "gemini"
)

// InputError is a caller mistake (bad voice, bad script), not a service
// failure. Callers map it to a 400.
type InputError struct{ Msg string }

func (e InputError) Error() string { return e.Msg }

// VoiceRef names a voice at one provider. The zero value means "no voice".
type VoiceRef struct {
	Provider Provider
	Voice    string
}

// GeminiVoice is one prebuilt Gemini voice.
type GeminiVoice struct{ Name, Description string }

// GeminiVoices are the 30 prebuilt Gemini voices.
var GeminiVoices = []GeminiVoice{
	{"Zephyr", "Bright"}, {"Puck", "Upbeat"}, {"Charon", "Informative"}, {"Kore", "Firm"},
	{"Fenrir", "Excitable"}, {"Leda", "Youthful"}, {"Orus", "Firm"}, {"Aoede", "Breezy"},
	{"Callirrhoe", "Easy-going"}, {"Autonoe", "Bright"}, {"Enceladus", "Breathy"}, {"Iapetus", "Clear"},
	{"Umbriel", "Easy-going"}, {"Algieba", "Smooth"}, {"Despina", "Smooth"}, {"Erinome", "Clear"},
	{"Algenib", "Gravelly"}, {"Rasalgethi", "Informative"}, {"Laomedeia", "Upbeat"}, {"Achernar", "Soft"},
	{"Alnilam", "Firm"}, {"Schedar", "Even"}, {"Gacrux", "Mature"}, {"Pulcherrima", "Forward"},
	{"Achird", "Friendly"}, {"Zubenelgenubi", "Casual"}, {"Vindemiatrix", "Gentle"}, {"Sadachbia", "Lively"},
	{"Sadaltager", "Knowledgeable"}, {"Sulafat", "Warm"},
}

// ParseVoiceRef reads "gemini:<Name>", "elevenlabs:<id>" or a bare
// ElevenLabs voice ID. "" is the zero VoiceRef.
func ParseVoiceRef(s string) (VoiceRef, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return VoiceRef{}, nil
	}
	if name, ok := strings.CutPrefix(s, "gemini:"); ok {
		name = strings.TrimSpace(name)
		for _, v := range GeminiVoices {
			if strings.EqualFold(v.Name, name) {
				return VoiceRef{ProviderGemini, v.Name}, nil
			}
		}
		return VoiceRef{}, InputError{"suara Gemini tidak dikenal: " + name}
	}
	if id, ok := strings.CutPrefix(s, "elevenlabs:"); ok {
		if s = strings.TrimSpace(id); s == "" {
			return VoiceRef{}, InputError{"suara kosong; pilih suara di halaman Agent atau persona"}
		}
	}
	return VoiceRef{ProviderElevenLabs, s}, nil
}

// String is "gemini:Kore" or the bare ElevenLabs ID.
func (r VoiceRef) String() string {
	if r.Provider == ProviderGemini {
		return "gemini:" + r.Voice
	}
	return r.Voice
}
