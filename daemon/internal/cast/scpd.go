package cast

// Service descriptions (SCPD): the actions each service offers, generated from a compact
// table so they always match what renderer.go implements.

import (
	"crypto/rand"
	"fmt"
	"strings"
)

type arg struct{ name, dir, variable string }

type stateVar struct {
	name, typ string
	allowed   []string
	events    bool
}

type service struct {
	actions map[string][]arg
	order   []string
	vars    []stateVar
}

func in(name, v string) arg  { return arg{name, "in", v} }
func out(name, v string) arg { return arg{name, "out", v} }

var instance = in("InstanceID", "A_ARG_TYPE_InstanceID")

var services = map[string]service{
	"AVTransport": {
		order: []string{"SetAVTransportURI", "Play", "Pause", "Stop", "Seek", "GetTransportInfo", "GetPositionInfo",
			"GetMediaInfo", "GetTransportSettings", "GetDeviceCapabilities", "GetCurrentTransportActions"},
		actions: map[string][]arg{
			"SetAVTransportURI":          {instance, in("CurrentURI", "AVTransportURI"), in("CurrentURIMetaData", "AVTransportURIMetaData")},
			"Play":                       {instance, in("Speed", "TransportPlaySpeed")},
			"Pause":                      {instance},
			"Stop":                       {instance},
			"Seek":                       {instance, in("Unit", "A_ARG_TYPE_SeekMode"), in("Target", "A_ARG_TYPE_SeekTarget")},
			"GetTransportInfo":           {instance, out("CurrentTransportState", "TransportState"), out("CurrentTransportStatus", "TransportStatus"), out("CurrentSpeed", "TransportPlaySpeed")},
			"GetPositionInfo":            {instance, out("Track", "CurrentTrack"), out("TrackDuration", "CurrentTrackDuration"), out("TrackMetaData", "CurrentTrackMetaData"), out("TrackURI", "CurrentTrackURI"), out("RelTime", "RelativeTimePosition"), out("AbsTime", "AbsoluteTimePosition"), out("RelCount", "RelativeCounterPosition"), out("AbsCount", "AbsoluteCounterPosition")},
			"GetMediaInfo":               {instance, out("NrTracks", "NumberOfTracks"), out("MediaDuration", "CurrentMediaDuration"), out("CurrentURI", "AVTransportURI"), out("CurrentURIMetaData", "AVTransportURIMetaData"), out("NextURI", "NextAVTransportURI"), out("NextURIMetaData", "NextAVTransportURIMetaData"), out("PlayMedium", "PlaybackStorageMedium"), out("RecordMedium", "RecordStorageMedium"), out("WriteStatus", "RecordMediumWriteStatus")},
			"GetTransportSettings":       {instance, out("PlayMode", "CurrentPlayMode"), out("RecQualityMode", "CurrentRecordQualityMode")},
			"GetDeviceCapabilities":      {instance, out("PlayMedia", "PossiblePlaybackStorageMedia"), out("RecMedia", "PossibleRecordStorageMedia"), out("RecQualityModes", "PossibleRecordQualityModes")},
			"GetCurrentTransportActions": {instance, out("Actions", "CurrentTransportActions")},
		},
		vars: []stateVar{
			{"TransportState", "string", []string{"STOPPED", "PLAYING", "PAUSED_PLAYBACK", "TRANSITIONING", "NO_MEDIA_PRESENT"}, false},
			{"TransportStatus", "string", []string{"OK", "ERROR_OCCURRED"}, false},
			{"TransportPlaySpeed", "string", []string{"1"}, false},
			{"AVTransportURI", "string", nil, false}, {"AVTransportURIMetaData", "string", nil, false},
			{"NextAVTransportURI", "string", nil, false}, {"NextAVTransportURIMetaData", "string", nil, false},
			{"CurrentTrack", "ui4", nil, false}, {"CurrentTrackDuration", "string", nil, false},
			{"CurrentTrackMetaData", "string", nil, false}, {"CurrentTrackURI", "string", nil, false},
			{"RelativeTimePosition", "string", nil, false}, {"AbsoluteTimePosition", "string", nil, false},
			{"RelativeCounterPosition", "i4", nil, false}, {"AbsoluteCounterPosition", "i4", nil, false},
			{"NumberOfTracks", "ui4", nil, false}, {"CurrentMediaDuration", "string", nil, false},
			{"PlaybackStorageMedium", "string", nil, false}, {"RecordStorageMedium", "string", nil, false},
			{"RecordMediumWriteStatus", "string", nil, false}, {"CurrentPlayMode", "string", []string{"NORMAL"}, false},
			{"CurrentRecordQualityMode", "string", nil, false}, {"PossiblePlaybackStorageMedia", "string", nil, false},
			{"PossibleRecordStorageMedia", "string", nil, false}, {"PossibleRecordQualityModes", "string", nil, false},
			{"CurrentTransportActions", "string", nil, false}, {"LastChange", "string", nil, true},
			{"A_ARG_TYPE_InstanceID", "ui4", nil, false},
			{"A_ARG_TYPE_SeekMode", "string", []string{"REL_TIME", "ABS_TIME", "TRACK_NR"}, false},
			{"A_ARG_TYPE_SeekTarget", "string", nil, false},
		},
	},
	"RenderingControl": {
		order: []string{"GetVolume", "SetVolume", "GetMute", "SetMute"},
		actions: map[string][]arg{
			"GetVolume": {instance, in("Channel", "A_ARG_TYPE_Channel"), out("CurrentVolume", "Volume")},
			"SetVolume": {instance, in("Channel", "A_ARG_TYPE_Channel"), in("DesiredVolume", "Volume")},
			"GetMute":   {instance, in("Channel", "A_ARG_TYPE_Channel"), out("CurrentMute", "Mute")},
			"SetMute":   {instance, in("Channel", "A_ARG_TYPE_Channel"), in("DesiredMute", "Mute")},
		},
		vars: []stateVar{
			{"Volume", "ui2", nil, false}, {"Mute", "boolean", nil, false}, {"LastChange", "string", nil, true},
			{"A_ARG_TYPE_InstanceID", "ui4", nil, false}, {"A_ARG_TYPE_Channel", "string", []string{"Master"}, false},
		},
	},
	"ConnectionManager": {
		order: []string{"GetProtocolInfo", "GetCurrentConnectionIDs", "GetCurrentConnectionInfo"},
		actions: map[string][]arg{
			"GetProtocolInfo":         {out("Source", "SourceProtocolInfo"), out("Sink", "SinkProtocolInfo")},
			"GetCurrentConnectionIDs": {out("ConnectionIDs", "CurrentConnectionIDs")},
			"GetCurrentConnectionInfo": {in("ConnectionID", "A_ARG_TYPE_ConnectionID"), out("RcsID", "A_ARG_TYPE_RcsID"),
				out("AVTransportID", "A_ARG_TYPE_AVTransportID"), out("ProtocolInfo", "A_ARG_TYPE_ProtocolInfo"),
				out("PeerConnectionManager", "A_ARG_TYPE_ConnectionManager"), out("PeerConnectionID", "A_ARG_TYPE_ConnectionID"),
				out("Direction", "A_ARG_TYPE_Direction"), out("Status", "A_ARG_TYPE_ConnectionStatus")},
		},
		vars: []stateVar{
			{"SourceProtocolInfo", "string", nil, true}, {"SinkProtocolInfo", "string", nil, true},
			{"CurrentConnectionIDs", "string", nil, true}, {"A_ARG_TYPE_ConnectionID", "i4", nil, false},
			{"A_ARG_TYPE_RcsID", "i4", nil, false}, {"A_ARG_TYPE_AVTransportID", "i4", nil, false},
			{"A_ARG_TYPE_ProtocolInfo", "string", nil, false}, {"A_ARG_TYPE_ConnectionManager", "string", nil, false},
			{"A_ARG_TYPE_Direction", "string", []string{"Input", "Output"}, false},
			{"A_ARG_TYPE_ConnectionStatus", "string", []string{"OK", "ContentFormatMismatch", "InsufficientBandwidth", "UnreliableChannel", "Unknown"}, false},
		},
	},
}

var scpds = func() map[string]string {
	m := map[string]string{}
	for name, s := range services {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n" +
			`<scpd xmlns="urn:schemas-upnp-org:service-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><actionList>`)
		for _, a := range s.order {
			fmt.Fprintf(&b, "<action><name>%s</name><argumentList>", a)
			for _, g := range s.actions[a] {
				fmt.Fprintf(&b, "<argument><name>%s</name><direction>%s</direction><relatedStateVariable>%s</relatedStateVariable></argument>", g.name, g.dir, g.variable)
			}
			b.WriteString("</argumentList></action>")
		}
		b.WriteString("</actionList><serviceStateTable>")
		for _, v := range s.vars {
			ev := "no"
			if v.events {
				ev = "yes"
			}
			fmt.Fprintf(&b, `<stateVariable sendEvents="%s"><name>%s</name><dataType>%s</dataType>`, ev, v.name, v.typ)
			if len(v.allowed) > 0 {
				b.WriteString("<allowedValueList>")
				for _, a := range v.allowed {
					fmt.Fprintf(&b, "<allowedValue>%s</allowedValue>", a)
				}
				b.WriteString("</allowedValueList>")
			}
			b.WriteString("</stateVariable>")
		}
		b.WriteString("</serviceStateTable></scpd>")
		m[name] = b.String()
	}
	return m
}()

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// NewUUID makes a random UPnP device id (store it so the TV keeps the same one).
func NewUUID() string { return newUUID() }
