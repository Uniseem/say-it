package protocol

// Replay uses private stdin/stdout pipes. Audio is mono PCM16 at 16 kHz.
type Replay struct {
	URL, Token                          string
	Start                               Start
	Language                            string
	PCM                                 []byte
	Realtime, PreviewOnly, MockProvider bool
	DropMS                              int
	CancelMS                            int
	SwitchMS                            int
	NextStyle, NextFormat               string
}

type ReplayResult struct {
	Status, Local, Raw, Text, Error          string
	Updates, Segments, Previews              int
	FirstLocal, FirstASR, FirstEdit, Elapsed int64
	Recovered                                bool
}
