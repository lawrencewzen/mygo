package ui

import (
	"testing"
	"time"
)

func boolPtr(v bool) *bool { return &v }

func TestReduceMotionOverride(t *testing.T) {
	t.Run("PreferenceSurvivesSettingsChange", func(t *testing.T) {
		var override *bool
		var gotPref bool
		var gotOverride *bool
		tt := NewTester(func(c *Context) {
			c.SetReduceMotionOverride(override)
			gotPref = c.Preferences().ReduceMotion
			gotOverride = c.ReduceMotionOverride()
		}, 200, 200)

		tt.SetPreferences(Preferences{ReduceMotion: true, TextScale: 1})
		tt.Frame()
		if !gotPref || gotOverride != nil {
			t.Fatalf("nil override with OS ReduceMotion=true: gotPref=%v gotOverride=%v", gotPref, gotOverride)
		}

		override = boolPtr(false)
		tt.Frame()
		if gotPref || gotOverride == nil || *gotOverride {
			t.Fatalf("false override with OS ReduceMotion=true: gotPref=%v gotOverride=%v", gotPref, gotOverride)
		}

		// Simulate WM_SETTINGCHANGE / themeChanged clearing prefsKnown.
		tt.SetPreferences(Preferences{ReduceMotion: true, TextScale: 1})
		tt.Frame()
		if gotPref {
			t.Fatalf("false override lost after SetPreferences")
		}

		override = boolPtr(true)
		tt.SetPreferences(Preferences{ReduceMotion: false, TextScale: 1})
		tt.Frame()
		if !gotPref || gotOverride == nil || !*gotOverride {
			t.Fatalf("true override with OS ReduceMotion=false: gotPref=%v gotOverride=%v", gotPref, gotOverride)
		}

		override = nil
		tt.Frame()
		if gotPref || gotOverride != nil {
			t.Fatalf("nil override with OS ReduceMotion=false: gotPref=%v gotOverride=%v", gotPref, gotOverride)
		}
	})

	t.Run("ElementTransition", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			osReduce bool
			override *bool
			wantMove bool
		}{
			{"nil_os_false", false, nil, true},
			{"nil_os_true", true, nil, false},
			{"force_false_over_os_true", true, boolPtr(false), true},
			{"force_true_over_os_false", false, boolPtr(true), false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				show := false
				var enterY float32
				tt := NewTester(func(c *Context) {
					c.SetReduceMotionOverride(tc.override)
					Box(c).Size(200, 200).Children(func() {
						if show {
							e := Box(c).Key("enter").Size(20, 20).Transition(ElementTransition{
								Duration: 100 * time.Millisecond,
								Ease:     Linear,
								Enter:    &Motion{Y: 30},
							})
							enterY = e.Bounds().Y
						}
					})
				}, 200, 200)
				tt.SetPreferences(Preferences{ReduceMotion: tc.osReduce, TextScale: 1})
				tt.Frame()
				show = true
				tt.Frame()
				tt.Advance(50 * time.Millisecond)
				tt.Frame()
				if tc.wantMove && enterY == 0 {
					t.Errorf("expected motion enter offset, got y=%v", enterY)
				}
				if !tc.wantMove && enterY != 0 {
					t.Errorf("expected reduced motion (no Y offset), got y=%v", enterY)
				}
			})
		}
	})

	t.Run("WheelSmoothing", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			osReduce bool
			override *bool
			wantImm  bool // immediate jump to target without smoothing
		}{
			{"nil_os_false", false, nil, false},
			{"nil_os_true", true, nil, true},
			{"force_false_over_os_true", true, boolPtr(false), false},
			{"force_true_over_os_false", false, boolPtr(true), true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var s ScrollState
				tt := NewTester(func(c *Context) {
					c.SetReduceMotionOverride(tc.override)
					Scroll(c).Fill().TrackScroll(&s).Children(func() {
						Box(c).Height(1000).Shrink(0)
					})
				}, 200, 200)
				tt.SetPreferences(Preferences{ReduceMotion: tc.osReduce, TextScale: 1})
				tt.Frame()
				tt.Move(100, 100)
				tt.Wheel(100, 100, 0, 100)
				if tc.wantImm && s.Y != 100 {
					t.Errorf("expected immediate wheel scroll to 100, got %v", s.Y)
				}
				if !tc.wantImm && s.Y == 100 {
					t.Errorf("expected smoothed wheel scroll (<100 on first frame), got %v", s.Y)
				}
			})
		}
	})

	t.Run("ListFollowAndMoveAnimation", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			osReduce bool
			override *bool
			wantAnim bool
		}{
			{"nil_os_false", false, nil, true},
			{"nil_os_true", true, nil, false},
			{"force_false_over_os_true", true, boolPtr(false), true},
			{"force_true_over_os_false", false, boolPtr(true), false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// Test FollowAnimation & MoveAnimation
				s := ListState{
					FollowAnimation: &Animation{Duration: 200 * time.Millisecond, Ease: Linear},
					MoveAnimation:   &Animation{Duration: 200 * time.Millisecond, Ease: Linear},
					Key:             func(i int) any { return i },
				}
				s.ScrollToEnd()
				ids := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}
				tt := NewTester(func(c *Context) {
					c.SetReduceMotionOverride(tc.override)
					List(c, &s, len(ids), func(i int) {
						Box(c).Height(40)
					}).Size(200, 200)
				}, 200, 200)
				tt.SetPreferences(Preferences{ReduceMotion: tc.osReduce, TextScale: 1})
				tt.Frame()
				// Drop first 2 items to trigger MoveAnimation, and append 1 to trigger FollowAnimation.
				ids = append(ids[2:], 12)
				tt.Frame()
				pending := tt.FramePending()
				if tc.wantAnim && !pending {
					t.Errorf("expected List animation frame pending, got false")
				}
				if !tc.wantAnim && pending {
					t.Errorf("expected no List animation frame pending under ReduceMotion, got true")
				}
			})
		}
	})
}
