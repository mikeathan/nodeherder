package main

import "testing"

func TestParseProfiles(t *testing.T) {
	body := []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema"><s:Body><trt:GetProfilesResponse><trt:Profiles token="profile_1"><tt:Name>mainStream</tt:Name><tt:VideoEncoderConfiguration><tt:Encoding>H264</tt:Encoding><tt:Resolution><tt:Width>1920</tt:Width><tt:Height>1080</tt:Height></tt:Resolution><tt:RateControl><tt:FrameRateLimit>15</tt:FrameRateLimit></tt:RateControl></tt:VideoEncoderConfiguration></trt:Profiles></trt:GetProfilesResponse></s:Body></s:Envelope>`)
	profiles := parseProfiles(body)
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}
	profile := profiles[0]
	if profile.Token != "profile_1" || profile.Encoding != "H264" || profile.Width != 1920 || profile.Height != 1080 || profile.FrameRate != 15 {
		t.Fatalf("unexpected profile: %+v", profile)
	}
}

func TestExtractEventTopics(t *testing.T) {
	body := []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><tev:GetEventPropertiesResponse xmlns:tev="http://www.onvif.org/ver10/events/wsdl"><wsnt:TopicSet xmlns:wsnt="http://docs.oasis-open.org/wsn/b-2"><tns1:RuleEngine xmlns:tns1="http://www.onvif.org/ver10/topics"><tns1:CellMotionDetector><tns1:Motion/></tns1:CellMotionDetector></tns1:RuleEngine></wsnt:TopicSet></tev:GetEventPropertiesResponse></s:Body></s:Envelope>`)
	topics := extractEventTopics(body)
	found := false
	for _, topic := range topics {
		if topic == "RuleEngine/CellMotionDetector/Motion" {
			found = true
		}
	}
	if !found {
		t.Fatalf("motion topic not found in %+v", topics)
	}
}

func TestParseDeviceInformation(t *testing.T) {
	body := []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><s:Body><tds:GetDeviceInformationResponse><tds:Manufacturer>TP-Link</tds:Manufacturer><tds:Model>Tapo C210</tds:Model><tds:FirmwareVersion>1.2.3</tds:FirmwareVersion></tds:GetDeviceInformationResponse></s:Body></s:Envelope>`)
	var result ONVIFResult
	parseDeviceInformation(body, &result)
	if result.Manufacturer != "TP-Link" || result.Model != "Tapo C210" || result.Firmware != "1.2.3" {
		t.Fatalf("unexpected device info: %+v", result)
	}
}
