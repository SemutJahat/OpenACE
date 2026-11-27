package tts

import "strings"

// Provider is the speech service behind a voice.
type Provider string

// ProviderGemini is the only provider: Gemini's prebuilt voices.
const ProviderGemini Provider = "gemini"

// errNotGemini refuses a voice reference that is not gemini:<Name>.
const errNotGemini = "ElevenLabs voices are no longer supported; pick a Gemini voice"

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

// ParseVoiceRef reads "gemini:<Name>". "" is the zero VoiceRef; anything
// else (such as an old ElevenLabs voice ID) is an InputError.
func ParseVoiceRef(s string) (VoiceRef, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return VoiceRef{}, nil
	}
	name, ok := strings.CutPrefix(s, "gemini:")
	if !ok {
		return VoiceRef{}, InputError{errNotGemini}
	}
	name = strings.TrimSpace(name)
	for _, v := range GeminiVoices {
		if strings.EqualFold(v.Name, name) {
			return VoiceRef{ProviderGemini, v.Name}, nil
		}
	}
	return VoiceRef{}, InputError{"unknown Gemini voice: " + name}
}

// String is "gemini:Kore", or "" for the zero VoiceRef.
func (r VoiceRef) String() string {
	if r.Voice == "" {
		return ""
	}
	return "gemini:" + r.Voice
}
