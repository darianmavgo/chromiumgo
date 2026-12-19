// Package markup emits native declarative UI markup (WPF XAML for Windows 11
// and SwiftUI for macOS) directly from Go browser state, following GoDeep's
// server-driven native view paradigm (xaml/template + GoDeepView).
package markup

import (
	"fmt"
	"strings"

	"github.com/darianmavgo/chromiumgo/browser"
)

// EscapeXAMLAttr escapes a string for use inside a double-quoted XAML attribute.
// A leading '{' is prefixed with "{}" so WPF does not interpret it as a markup
// extension (matching godeep/xaml/template).
func EscapeXAMLAttr(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	if strings.HasPrefix(s, "{") {
		b.WriteString("{}")
	}
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\n':
			b.WriteString("&#xA;")
		case '\r':
			b.WriteString("&#xD;")
		case '\t':
			b.WriteString("&#x9;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func activeTab(state browser.StateSnapshot) browser.TabInfo {
	for _, t := range state.Tabs {
		if t.ID == state.ActiveTabID {
			return t
		}
	}
	if len(state.Tabs) > 0 {
		return state.Tabs[0]
	}
	return browser.TabInfo{}
}

// RenderXAML emits a complete, self-contained WPF XAML DockPanel for the
// current browser chrome state. The thin Windows 11 host loads it with
// XamlReader.Load, binds the viewport Image ("viewport_image") to the engine's
// double-buffered RGBA frames, and routes element events back via ui.input.
func RenderXAML(state browser.StateSnapshot) string {
	act := activeTab(state)

	winTitle := strings.TrimSpace(act.Title)
	if winTitle == "" {
		winTitle = "New Tab"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<DockPanel xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml" LastChildFill="True" Background="#1E1E1E" Tag="%s">`, EscapeXAMLAttr(winTitle+" — ChromiumGo"))
	b.WriteString("\n")
	// Dark Fluent styles so disabled buttons stay dark (instead of WPF's default white/gray)
	// and buttons/omnibox get crisp Windows 11 rounded corners + hover states.
	b.WriteString(`  <DockPanel.Resources>
    <Style TargetType="Button">
      <Setter Property="Template">
        <Setter.Value>
          <ControlTemplate TargetType="Button">
            <Border x:Name="bd" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6" Padding="{TemplateBinding Padding}">
              <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center"/>
            </Border>
            <ControlTemplate.Triggers>
              <Trigger Property="IsMouseOver" Value="True">
                <Setter TargetName="bd" Property="Opacity" Value="0.86"/>
              </Trigger>
              <Trigger Property="IsPressed" Value="True">
                <Setter TargetName="bd" Property="Opacity" Value="0.72"/>
              </Trigger>
              <Trigger Property="IsEnabled" Value="False">
                <Setter TargetName="bd" Property="Background" Value="#2D2E32"/>
                <Setter Property="Foreground" Value="#5F6368"/>
              </Trigger>
            </ControlTemplate.Triggers>
          </ControlTemplate>
        </Setter.Value>
      </Setter>
    </Style>
    <Style TargetType="TextBox">
      <Setter Property="Template">
        <Setter.Value>
          <ControlTemplate TargetType="TextBox">
            <Border x:Name="bd" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="14" Padding="{TemplateBinding Padding}">
              <ScrollViewer x:Name="PART_ContentHost" VerticalAlignment="Center"/>
            </Border>
            <ControlTemplate.Triggers>
              <Trigger Property="IsKeyboardFocused" Value="True">
                <Setter TargetName="bd" Property="BorderBrush" Value="#8AB4F8"/>
              </Trigger>
            </ControlTemplate.Triggers>
          </ControlTemplate>
        </Setter.Value>
      </Setter>
    </Style>
  </DockPanel.Resources>
`)

	// 1. Tab strip (top) — active tab merges seamlessly into #292A2D toolbar below.
	b.WriteString(`  <Border DockPanel.Dock="Top" Background="#202124" BorderBrush="#33363A" BorderThickness="0,0,0,1" Padding="6,6,6,0">` + "\n")
	b.WriteString(`    <StackPanel Orientation="Horizontal">` + "\n")
	for _, t := range state.Tabs {
		isActive := t.ID == state.ActiveTabID
		bg := "#26282C"
		fg := "#9AA0A6"
		margin := "0,0,4,0"
		if isActive {
			bg = "#292A2D"
			fg = "#FFFFFF"
			margin = "0,0,4,-1"
		}
		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = t.URL
		}
		if title == "" {
			title = "New Tab"
		}
		if len(title) > 26 {
			title = title[:25] + "…"
		}
		if t.Loading {
			title = "⟳ " + title
		}
		fmt.Fprintf(&b, `      <Border Background="%s" CornerRadius="8,8,0,0" Margin="%s" Padding="10,5">`+"\n", bg, margin)
		b.WriteString(`        <StackPanel Orientation="Horizontal">` + "\n")
		fmt.Fprintf(&b, `          <Button x:Name="tab_select_%d" Content="%s" Foreground="%s" Background="Transparent" BorderThickness="0" Padding="2,2,8,2" FontSize="12" Cursor="Hand"/>`+"\n",
			t.ID, EscapeXAMLAttr(title), fg)
		fmt.Fprintf(&b, `          <Button x:Name="tab_close_%d" Content="×" Foreground="#9AA0A6" Background="Transparent" BorderThickness="0" Padding="4,0" FontSize="12" Cursor="Hand"/>`+"\n",
			t.ID)
		b.WriteString(`        </StackPanel>` + "\n")
		b.WriteString(`      </Border>` + "\n")
	}
	b.WriteString(`      <Button x:Name="tab_new" Content="+" Foreground="#E8EAED" Background="Transparent" BorderThickness="0" Padding="10,4" FontSize="14" FontWeight="SemiBold" Cursor="Hand" ToolTip="New Tab (Ctrl+T)"/>` + "\n")
	b.WriteString(`    </StackPanel>` + "\n")
	b.WriteString(`  </Border>` + "\n")

	// 2. Navigation toolbar + Omnibox (top)
	backEnabled := "False"
	if act.CanGoBack {
		backEnabled = "True"
	}
	fwdEnabled := "False"
	if act.CanGoForward {
		fwdEnabled = "True"
	}
	reloadLabel := "↻"
	if act.Loading {
		reloadLabel = "✕"
	}

	b.WriteString(`  <Border DockPanel.Dock="Top" Background="#292A2D" BorderBrush="#3C4043" BorderThickness="0,0,0,1" Padding="8,6">` + "\n")
	b.WriteString(`    <DockPanel LastChildFill="True">` + "\n")
	b.WriteString(`      <StackPanel DockPanel.Dock="Left" Orientation="Horizontal" Margin="0,0,8,0">` + "\n")
	fmt.Fprintf(&b, `        <Button x:Name="nav_back" Content="←" IsEnabled="%s" Width="30" Height="28" Margin="0,0,4,0" Background="#35373C" Foreground="#E8EAED" BorderThickness="0" FontSize="13" Cursor="Hand" ToolTip="Back"/>`+"\n", backEnabled)
	fmt.Fprintf(&b, `        <Button x:Name="nav_forward" Content="→" IsEnabled="%s" Width="30" Height="28" Margin="0,0,4,0" Background="#35373C" Foreground="#E8EAED" BorderThickness="0" FontSize="13" Cursor="Hand" ToolTip="Forward"/>`+"\n", fwdEnabled)
	fmt.Fprintf(&b, `        <Button x:Name="nav_reload" Content="%s" Width="30" Height="28" Background="#35373C" Foreground="#E8EAED" BorderThickness="0" FontSize="13" Cursor="Hand" ToolTip="Reload"/>`+"\n", reloadLabel)
	b.WriteString(`      </StackPanel>` + "\n")
	b.WriteString(`      <Button x:Name="nav_go" DockPanel.Dock="Right" Content="Go" Width="46" Height="28" Margin="8,0,0,0" Background="#1A73E8" Foreground="#FFFFFF" BorderThickness="0" FontWeight="SemiBold" Cursor="Hand"/>` + "\n")
	fmt.Fprintf(&b, `      <TextBox x:Name="omnibox" Text="%s" Height="28" VerticalContentAlignment="Center" Padding="12,0" Background="#202124" Foreground="#E8EAED" CaretBrush="#E8EAED" BorderBrush="#4A4D52" BorderThickness="1" FontSize="13"/>`+"\n",
		EscapeXAMLAttr(act.URL))
	b.WriteString(`    </DockPanel>` + "\n")
	b.WriteString(`  </Border>` + "\n")

	// 3. Status bar (bottom)
	status := state.HoverURL
	if status == "" && act.Loading {
		status = "Loading " + act.URL + "…"
	}
	if status == "" {
		status = "ChromiumGo · Windows 11 XAML Host"
	}
	b.WriteString(`  <Border DockPanel.Dock="Bottom" Background="#202124" BorderBrush="#33363A" BorderThickness="0,1,0,0" Padding="8,3">` + "\n")
	fmt.Fprintf(&b, `    <TextBlock x:Name="status_text" Text="%s" Foreground="#9AA0A6" FontSize="11" TextTrimming="CharacterEllipsis"/>`+"\n",
		EscapeXAMLAttr(status))
	b.WriteString(`  </Border>` + "\n")

	// 4. Center viewport (fills remaining space; Focusable so keyboard typing/paste routes to web page)
	b.WriteString(`  <Border x:Name="viewport_host" Background="#FFFFFF" ClipToBounds="True" Focusable="True" FocusVisualStyle="{x:Null}">` + "\n")
	b.WriteString(`    <Image x:Name="viewport_image" Stretch="None" HorizontalAlignment="Left" VerticalAlignment="Top" SnapsToDevicePixels="True"/>` + "\n")
	b.WriteString(`  </Border>` + "\n")

	b.WriteString(`</DockPanel>`)
	return b.String()
}
