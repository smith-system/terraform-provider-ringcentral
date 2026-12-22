package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/smith-system/terraform-provider-ringcentral/internal/rcmock"
)

var (
	audioOne = []byte{0xff, 0xfb, 0x90, 0x64, 0x00, 0x0d, 0x0a, 0x2d, 0x2d, 0x01}
	audioTwo = []byte{0xff, 0xfb, 0x90, 0x64, 0x00, 0x0d, 0x0a, 0x2d, 0x2d, 0x02, 0x03}
)

func writeAudio(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func audioHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func expectUpload(s *rcmock.Server, id, fileName, contentType string, content []byte) error {
	up, ok := s.AudioUpload(id)
	if !ok {
		return fmt.Errorf("the mock has no upload for %s", id)
	}
	got := fmt.Sprint(up.FileName, " ", up.ContentType, " ", up.Size, " ", up.SHA256)
	return expect("upload "+id, got, fmt.Sprint(fileName, " ", contentType, " ", len(content), " ", audioHash(content)))
}

func planAction(name string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, action)}}
}

func TestIVRPromptResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	dir := t.TempDir()
	source := writeAudio(t, dir, "greet.mp3", audioOne)
	const name = "ringcentral_ivr_prompt.main"
	config := func(file, filename string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_ivr_prompt" "main" {
  source = %q
  %s
}
resource "ringcentral_ivr_menu" "main" {
  name   = "Audio Menu"
  prompt = {
    mode     = "Audio"
    audio_id = ringcentral_ivr_prompt.main.id
  }
}`, file, filename)
	}
	const posts = "/account/~/ivr-prompts"
	var first, id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := expect("prompts after destroy", s.Len("ivr-prompts"), 1); err != nil {
				return err
			}
			return expect("delete calls", len(s.Find("DELETE", "/ivr-prompts/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config(source, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "filename", "greet.mp3"),
					resource.TestCheckResourceAttr(name, "content_type", "audio/mpeg"),
					resource.TestCheckResourceAttr(name, "source_hash", audioHash(audioOne)),
					resource.TestCheckResourceAttrSet(name, "content_uri"),
					resource.TestCheckResourceAttrPair("ringcentral_ivr_menu.main", "prompt.audio_id", name, "id"),
					func(st *terraform.State) (err error) {
						if first, err = stateID(st, name); err != nil {
							return err
						}
						up, _ := s.AudioUpload(first)
						if err := expect("name field", up.Fields["name"], "greet.mp3"); err != nil {
							return err
						}
						if err := expect("renames", len(s.Find("PUT", "/ivr-prompts/"+first)), 0); err != nil {
							return err
						}
						return expectUpload(s, first, "greet.mp3", "audio/mpeg", audioOne)
					},
				),
			},
			{
				Config:           config(source, `filename = "Main greeting"`),
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "filename", "Main greeting"),
					func(st *terraform.State) error {
						if now, _ := stateID(st, name); now != first {
							return fmt.Errorf("the prompt was replaced by a rename: %s became %s", first, now)
						}
						calls := s.Find("PUT", "/ivr-prompts/"+first)
						if len(calls) != 1 {
							return fmt.Errorf("rename calls = %d, want 1", len(calls))
						}
						if err := expect("rename body", calls[0].Body, `{"filename":"Main greeting"}`); err != nil {
							return err
						}
						return expect("uploads", len(s.Find("POST", posts)), 1)
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"source", "source_hash"}},
			{
				PreConfig:        func() { writeAudio(t, dir, "greet.mp3", audioTwo) },
				Config:           config(source, `filename = "Main greeting"`),
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "source_hash", audioHash(audioTwo)),
					resource.TestCheckResourceAttr(name, "filename", "Main greeting"),
					resource.TestCheckResourceAttrPair("ringcentral_ivr_menu.main", "prompt.audio_id", name, "id"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						if id == first {
							return fmt.Errorf("changed audio did not replace prompt %s", first)
						}
						if err := expect("old prompt deletes", len(s.Find("DELETE", "/ivr-prompts/"+first)), 1); err != nil {
							return err
						}
						if err := expect("old prompt in the mock", s.Object("ivr-prompts", first), ""); err != nil {
							return err
						}
						return expectUpload(s, id, "greet.mp3", "audio/mpeg", audioTwo)
					},
				),
			},
			{
				PreConfig:        func() { writeAudio(t, dir, "moved.mp3", audioTwo) },
				Config:           config(filepath.Join(dir, "moved.mp3"), `filename = "Main greeting"`),
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "source", filepath.Join(dir, "moved.mp3")),
					func(st *terraform.State) error {
						if now, _ := stateID(st, name); now != id {
							return fmt.Errorf("moving the file replaced prompt %s with %s", id, now)
						}
						if err := expect("renames after the move", len(s.Find("PUT", "/ivr-prompts/"+id)), 0); err != nil {
							return err
						}
						return expect("uploads", len(s.Find("POST", posts)), 2)
					},
				),
			},
		},
	})
}

func TestIVRPromptImportBlockAdoptsWithoutUpload(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	dir := t.TempDir()
	source := writeAudio(t, dir, "welcome.mp3", audioOne)
	const name = "ringcentral_ivr_prompt.welcome"
	body := fmt.Sprintf(`
resource "ringcentral_ivr_prompt" "welcome" {
  source = %q
}`, source)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config: providerBlock(s) + `
import {
  to = ringcentral_ivr_prompt.welcome
  id = "6001"
}` + body,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "6001"),
					resource.TestCheckResourceAttr(name, "filename", "welcome.mp3"),
					resource.TestCheckResourceAttr(name, "content_type", "audio/mpeg"),
					resource.TestCheckResourceAttr(name, "source_hash", audioHash(audioOne)),
					check(func() error {
						return expect("writes while adopting", len(s.Writes()), 0)
					}),
				),
			},
			{
				PreConfig:        func() { writeAudio(t, dir, "welcome.mp3", audioTwo) },
				Config:           providerBlock(s) + body,
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionReplace),
				Check: check(func() error {
					if err := expect("deletes of the adopted prompt", len(s.Find("DELETE", "/ivr-prompts/6001")), 1); err != nil {
						return err
					}
					return expect("uploads", len(s.Find("POST", "/account/~/ivr-prompts")), 1)
				}),
			},
		},
	})
}

func TestIVRPromptIsRenamedWhenRingCentralKeepsTheUploadName(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.UsePromptUploadName()
	source := writeAudio(t, t.TempDir(), "closing.wav", audioOne)
	const name = "ringcentral_ivr_prompt.closing"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_ivr_prompt" "closing" {
  source   = %q
  filename = "Holiday closing"
}`, source),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "filename", "Holiday closing"),
				resource.TestCheckResourceAttr(name, "content_type", "audio/wav"),
				func(st *terraform.State) error {
					id, err := stateID(st, name)
					if err != nil {
						return err
					}
					renamed, err := lastBody(s, "PUT", "/ivr-prompts/"+id)
					if err != nil {
						return err
					}
					if err := expect("rename body", renamed["filename"], "Holiday closing"); err != nil {
						return err
					}
					return expectUpload(s, id, "closing.wav", "audio/wav", audioOne)
				},
			),
		}},
	})
}

func TestIVRPromptRejectsFilesItCannotUpload(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	dir := t.TempDir()
	config := func(file string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_ivr_prompt" "bad" {
  source = %q
}`, file)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config:      config(writeAudio(t, dir, "notes.txt", audioOne)),
				ExpectError: regexp.MustCompile(`(?s)Unsupported audio file type.*is\s+not\s+an\s+\.mp3\s+or\s+\.wav\s+file`),
			},
			{
				Config:      config(filepath.Join(dir, "missing.mp3")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Unable to read the audio file.*missing\.mp3.*cannot\s+be\s+read`),
			},
			{
				Config:      config(writeAudio(t, dir, "silent.wav", nil)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Unable to read the audio file.*silent\.wav.*is\s+empty`),
			},
		},
	})
	if writes := s.Writes(); len(writes) != 0 {
		t.Fatalf("rejected files must not reach the API, saw %v", writes)
	}
}

func TestIVRPromptForbiddenUploadIsExplained(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.Deny("POST", "/restapi/v1.0/account/~/ivr-prompts")
	source := writeAudio(t, t.TempDir(), "greet.mp3", audioOne)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_ivr_prompt" "denied" {
  source = %q
}`, source),
			ExpectError: regexp.MustCompile(`(?s)Unable to upload the RingCentral IVR prompt.*"EditCompanyGreetings"`),
		}},
	})
}

func TestGreetingResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	dir := t.TempDir()
	source := writeAudio(t, dir, "voicemail.wav", audioOne)
	const name = "ringcentral_greeting.voicemail"
	config := func(file, rule string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_greeting" "voicemail" {
  extension_id      = "1001"
  type              = "Voicemail"
  answering_rule_id = %q
  source            = %q
}`, rule, file)
	}
	const posts = "/extension/1001/greeting"
	importID := func(st *terraform.State) (string, error) {
		id, err := stateID(st, name)
		return "1001/" + id, err
	}
	var first, second string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			for _, r := range s.Writes() {
				if r.Method != "POST" {
					return fmt.Errorf("a greeting has no update or delete call, saw %s %s", r.Method, r.Path)
				}
			}
			if s.Object("greetings", "1001/"+second) == "" {
				return fmt.Errorf("greeting %s must stay in the account after destroy", second)
			}
			return expect("greetings after destroy", s.Len("greetings"), 4)
		},
		Steps: []resource.TestStep{
			{
				Config: config(source, "business-hours-rule"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "content_type", "audio/wav"),
					resource.TestCheckResourceAttr(name, "source_hash", audioHash(audioOne)),
					resource.TestCheckResourceAttrSet(name, "content_uri"),
					func(st *terraform.State) (err error) {
						if first, err = stateID(st, name); err != nil {
							return err
						}
						up, _ := s.AudioUpload("1001/" + first)
						if err := expect("form fields", fmt.Sprint(up.Fields), "map[answeringRuleId:business-hours-rule type:Voicemail]"); err != nil {
							return err
						}
						return expectUpload(s, "1001/"+first, "voicemail.wav", "audio/wav", audioOne)
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID, ImportStateVerifyIgnore: []string{"source", "source_hash"}},
			{
				PreConfig:        func() { writeAudio(t, dir, "moved.wav", audioOne) },
				Config:           config(filepath.Join(dir, "moved.wav"), "business-hours-rule"),
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionUpdate),
				Check: func(st *terraform.State) error {
					if now, _ := stateID(st, name); now != first {
						return fmt.Errorf("moving the file replaced greeting %s with %s", first, now)
					}
					return expect("uploads after the move", len(s.Find("POST", posts)), 1)
				},
			},
			{
				PreConfig:        func() { writeAudio(t, dir, "moved.wav", audioTwo) },
				Config:           config(filepath.Join(dir, "moved.wav"), "business-hours-rule"),
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "source_hash", audioHash(audioTwo)),
					func(st *terraform.State) (err error) {
						if second, err = stateID(st, name); err != nil {
							return err
						}
						if second == first {
							return fmt.Errorf("changed audio did not upload a new greeting")
						}
						if s.Object("greetings", "1001/"+first) == "" {
							return fmt.Errorf("the old greeting %s cannot be deleted and must still exist", first)
						}
						return expectUpload(s, "1001/"+second, "moved.wav", "audio/wav", audioTwo)
					},
				),
			},
			{
				Config:           config(filepath.Join(dir, "moved.wav"), "after-hours-rule"),
				ConfigPlanChecks: planAction(name, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "answering_rule_id", "after-hours-rule"),
					func(st *terraform.State) (err error) {
						if second, err = stateID(st, name); err != nil {
							return err
						}
						up, _ := s.AudioUpload("1001/" + second)
						if err := expect("rule sent", up.Fields["answeringRuleId"], "after-hours-rule"); err != nil {
							return err
						}
						return expect("uploads", len(s.Find("POST", posts)), 3)
					},
				),
			},
			{
				ResourceName: name, ImportState: true, ImportStateId: "6101",
				ExpectError: regexp.MustCompile(`Use\s+the\s+form\s+<extension_id>/<greeting_id>`),
			},
		},
	})
}

func TestGreetingImportBlockAdoptsWithoutUpload(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	source := writeAudio(t, t.TempDir(), "voicemail.wav", audioOne)
	const name = "ringcentral_greeting.voicemail"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + fmt.Sprintf(`
import {
  to = ringcentral_greeting.voicemail
  id = "1001/6101"
}
resource "ringcentral_greeting" "voicemail" {
  extension_id      = "1001"
  type              = "Voicemail"
  answering_rule_id = "business-hours-rule"
  source            = %q
}`, source),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "6101"),
				resource.TestCheckResourceAttr(name, "content_type", "audio/wav"),
				resource.TestCheckResourceAttr(name, "source_hash", audioHash(audioOne)),
				check(func() error {
					return expect("writes while adopting", len(s.Writes()), 0)
				}),
			),
		}},
	})
}

func TestGreetingRejectsBadInput(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	source := writeAudio(t, t.TempDir(), "hold.mp3", audioOne)
	config := func(extension, kind, rule string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_greeting" "bad" {
  extension_id      = %q
  type              = %q
  answering_rule_id = %q
  source            = %q
}`, extension, kind, rule, source)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config:      config("1001", "Jingle", "business-hours-rule"),
				ExpectError: regexp.MustCompile(`type\s+value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      config("1001", "HoldMusic", "no-such-rule"),
				ExpectError: regexp.MustCompile(`(?s)Unable to upload the RingCentral greeting.*\[answeringRuleId\]\s+value\s+is\s+invalid`),
			},
			{
				Config:      config("424242", "HoldMusic", "business-hours-rule"),
				ExpectError: regexp.MustCompile(`(?s)Unable to upload the RingCentral greeting.*HTTP 404`),
			},
		},
	})
	if err := expect("greetings stored", s.Len("greetings"), 1); err != nil {
		t.Fatal(err)
	}
}

func TestAudioHashGuards(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := types.StringValue(writeAudio(t, dir, "Greet.MP3", audioOne))
	one, two := types.StringValue(audioHash(audioOne)), types.StringValue(audioHash(audioTwo))

	var diags diag.Diagnostics
	file := loadPlannedAudio(source, one, &diags)
	if file == nil || diags.HasError() || file.name != "Greet.MP3" || file.contentType != "audio/mpeg" || file.hash != one.ValueString() {
		t.Fatalf("file = %+v, diags = %v", file, diags)
	}
	if file := loadPlannedAudio(source, types.StringUnknown(), &diags); file == nil || diags.HasError() {
		t.Fatalf("an unknown planned hash must be accepted, diags = %v", diags)
	}
	if file := loadPlannedAudio(source, two, &diags); file != nil || diags.ErrorsCount() != 1 ||
		diags[0].Summary() != "The audio file changed after the plan was made" {
		t.Fatalf("a file that changed after the plan must be refused, diags = %v", diags)
	}

	diags = nil
	if got := settleAudioHash(source, two, one, &diags); !got.Equal(two) || diags.HasError() {
		t.Fatalf("a planned hash must be kept, got %s, diags = %v", got, diags)
	}
	if got := settleAudioHash(source, types.StringUnknown(), types.StringNull(), &diags); !got.Equal(one) || diags.HasError() {
		t.Fatalf("an unplanned hash must be read from the file, got %s, diags = %v", got, diags)
	}
	if got := settleAudioHash(source, types.StringUnknown(), one, &diags); !got.Equal(one) || diags.HasError() {
		t.Fatalf("unchanged content must be accepted, got %s, diags = %v", got, diags)
	}
	if got := settleAudioHash(source, types.StringUnknown(), two, &diags); !got.Equal(two) || diags.ErrorsCount() != 1 {
		t.Fatalf("changed content without a planned replacement must be refused, got %s, diags = %v", got, diags)
	}
	diags = nil
	missing := types.StringValue(filepath.Join(dir, "missing.wav"))
	if got := settleAudioHash(missing, types.StringUnknown(), one, &diags); !got.Equal(one) || diags.ErrorsCount() != 1 {
		t.Fatalf("a missing file must be reported, got %s, diags = %v", got, diags)
	}
}
