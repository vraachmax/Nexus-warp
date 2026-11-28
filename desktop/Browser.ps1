param([switch]$SelfTest, [switch]$Messenger)
$ErrorActionPreference = 'Stop'
$script:browserReady = $false
Add-Type -AssemblyName PresentationFramework
try {
    $lib = Join-Path $PSScriptRoot 'BrowserLib'
    $env:Path = "$lib;$env:Path"
    Add-Type -Path "$lib\Microsoft.Web.WebView2.Core.dll"
    Add-Type -Path "$lib\Microsoft.Web.WebView2.Wpf.dll"
    [xml]$layout = @'
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" Title="Nexus Browser" Width="1120" Height="740" Background="#101C24">
<DockPanel><Grid DockPanel.Dock="Top" Margin="10"><Grid.ColumnDefinitions><ColumnDefinition Width="Auto"/><ColumnDefinition Width="Auto"/><ColumnDefinition Width="Auto"/><ColumnDefinition/><ColumnDefinition Width="Auto"/></Grid.ColumnDefinitions>
<Button Name="Back" Content="←" Padding="12,5"/><Button Name="Forward" Grid.Column="1" Content="→" Padding="12,5"/><Button Name="Reload" Grid.Column="2" Content="↻" Padding="12,5"/>
<TextBox Name="Address" Grid.Column="3" Margin="8,0" VerticalContentAlignment="Center" Padding="8" ToolTip="HTTPS-адрес"/><Button Name="Go" Grid.Column="4" Content="Перейти" Padding="12,5"/></Grid>
<TextBlock Name="Message" DockPanel.Dock="Bottom" Foreground="#BED5DC" Margin="12,3" Text="Браузер Nexus · защищённое пространство"/>
<Grid Name="HostPanel"/></DockPanel></Window>
'@
    $win = [Windows.Markup.XamlReader]::Load((New-Object System.Xml.XmlNodeReader $layout))
    $view = New-Object Microsoft.Web.WebView2.Wpf.WebView2
    $options = New-Object Microsoft.Web.WebView2.Wpf.CoreWebView2CreationProperties
    $options.UserDataFolder = Join-Path $env:LOCALAPPDATA 'NexusBrowser\Profile'
    $options.AdditionalBrowserArguments = '--proxy-server=http://192.168.231.1:7898 --disable-quic --force-webrtc-ip-handling-policy=disable_non_proxied_udp'
    $view.CreationProperties = $options
    $null = $win.FindName('HostPanel').Children.Add($view)
    $address = $win.FindName('Address')
    $message = $win.FindName('Message')
    $bookmark = Join-Path $env:LOCALAPPDATA 'NexusBrowser\messenger.txt'
    if ($Messenger) {
        $win.Title = 'Nexus · Веб-мессенджер'
        $message.Text = 'Введите HTTPS-адрес веб-мессенджера. Nexus запомнит адрес сайта в гостевой Windows.'
    }
    function Visit-Address {
        $text = $address.Text.Trim()
        if ($text -notmatch '^[a-z][a-z0-9+.-]*:') { $text = 'https://' + $text }
        $uri = $null
        if ([Uri]::TryCreate($text,'Absolute',[ref]$uri) -and $uri.Scheme -eq 'https' -and $uri.Host -and !$uri.UserInfo) {
            if ($Messenger) {
                [IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($bookmark)) | Out-Null
                [IO.File]::WriteAllText($bookmark, $uri.GetLeftPart([UriPartial]::Authority))
            }
            $view.Source = $uri
        }
        else { $message.Text = 'Введите полный HTTPS-адрес сайта.' }
    }
    $view.Add_CoreWebView2InitializationCompleted({param($s,$eventArgs)
        if (!$eventArgs.IsSuccess) { $message.Text = 'Для запуска нужен Microsoft Edge WebView2 Runtime.'; return }
        $core = $s.CoreWebView2
        $core.Settings.AreHostObjectsAllowed = $false
        $core.Settings.IsWebMessageEnabled = $false
        $core.Add_PermissionRequested({param($sender,$request) $request.State = 'Deny' })
        $core.Add_NavigationStarting({param($sender,$navigation)
            if ($navigation.Uri -notmatch '^https://') { $navigation.Cancel = $true; $message.Text = 'Разрешены только HTTPS-страницы.' }
        })
        $core.Add_NewWindowRequested({param($sender,$popup)
            $popup.Handled = $true
            if ($popup.Uri -match '^https://') { $sender.Navigate($popup.Uri) }
        })
        $core.Add_LaunchingExternalUriScheme({param($sender,$external) $external.Cancel = $true })
        $core.Add_SourceChanged({param($sender,$change) $address.Text = $sender.Source })
        $core.Add_NavigationCompleted({param($sender,$navigation)
            $message.Text = if ($navigation.IsSuccess) { 'Nexus Browser' } else { "Ошибка загрузки: $($navigation.WebErrorStatus)" }
        })
        if ($Messenger -and (Test-Path -LiteralPath $bookmark)) {
            $address.Text = [IO.File]::ReadAllText($bookmark)
            Visit-Address
        }
        $address.Focus()
        if ($SelfTest) {
            $script:browserReady = !$core.Settings.AreHostObjectsAllowed -and !$core.Settings.IsWebMessageEnabled
            $win.Close()
        }
    })
    $win.FindName('Back').Add_Click({if ($view.CanGoBack) {$view.GoBack()}})
    $win.FindName('Forward').Add_Click({if ($view.CanGoForward) {$view.GoForward()}})
    $win.FindName('Reload').Add_Click({if ($view.CoreWebView2) {$view.Reload()}})
    $win.FindName('Go').Add_Click({Visit-Address})
    $address.Add_KeyDown({param($s,$key) if ($key.Key -eq 'Return') {Visit-Address}})
    $win.Add_Loaded({$null = $view.EnsureCoreWebView2Async($null)})
    $win.Add_Closed({$view.Dispose()})
    if ($SelfTest) {
        $deadline = New-Object Windows.Threading.DispatcherTimer
        $deadline.Interval = [timespan]::FromSeconds(45)
        $deadline.Add_Tick({ $deadline.Stop(); $win.Close() })
        $deadline.Start()
    }
    $null = $win.ShowDialog()
    if ($SelfTest) {
        $deadline.Stop()
        if (!$script:browserReady) { throw 'WebView2 did not initialize with expected settings.' }
    }
} catch { if ($SelfTest) { throw }; [Windows.MessageBox]::Show($_.Exception.Message,'Nexus Browser') }
