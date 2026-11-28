Add-Type -AssemblyName PresentationFramework
[xml]$layout = @'
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" Title="Nexus Desktop" Width="900" Height="620" MinWidth="590" MinHeight="430" Background="#111C24" Foreground="White" FontFamily="Segoe UI" WindowStartupLocation="CenterScreen">
  <Window.Resources><Style TargetType="Button"><Setter Property="Background" Value="#21363F"/><Setter Property="Foreground" Value="White"/><Setter Property="BorderBrush" Value="#40616B"/><Setter Property="Padding" Value="14"/><Setter Property="Margin" Value="0,0,10,10"/><Setter Property="HorizontalContentAlignment" Value="Left"/><Setter Property="FontSize" Value="17"/>
    <Setter Property="Template"><Setter.Value><ControlTemplate TargetType="Button">
      <Border Name="Tile" CornerRadius="12" Padding="{TemplateBinding Padding}" BorderThickness="1" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}">
        <ContentPresenter HorizontalAlignment="Left" VerticalAlignment="Center"/>
      </Border>
      <ControlTemplate.Triggers>
        <Trigger Property="IsMouseOver" Value="True"><Setter TargetName="Tile" Property="Background" Value="#284650"/><Setter TargetName="Tile" Property="BorderBrush" Value="#50C9C0"/></Trigger>
        <Trigger Property="IsKeyboardFocused" Value="True"><Setter TargetName="Tile" Property="BorderBrush" Value="#7EE6DA"/></Trigger>
      </ControlTemplate.Triggers>
    </ControlTemplate></Setter.Value></Setter></Style></Window.Resources>
  <Grid Margin="36"><StackPanel VerticalAlignment="Center">
  <TextBlock Foreground="#51D9CE" FontWeight="Bold" Text="NEXUS"/>
  <TextBlock FontSize="38" FontWeight="SemiBold" Margin="0,8,0,24" Text="Рабочее пространство"/>
  <UniformGrid Columns="2"><Button Name="Chat" Content="ChatGPT Desktop"/><Button Name="Claude" Content="Claude Desktop"/><Button Name="Browser" Content="Браузер Nexus"/><Button Name="Messenger" Content="Веб-мессенджер"/><Button Name="Files" Content="Мои документы"/></UniformGrid>
  <Button Name="Install" Visibility="Collapsed" Content="Завершить установку приложений"/><Button Name="Network" Content="Проверить доступность AI-сервисов"/><CheckBox Name="Observe" Foreground="White" Margin="0,6,0,8" Content="Проверять выходной IP и настраивать часовой пояс"/><TextBlock Name="NodeState" Foreground="#AED2D6" TextWrapping="Wrap"/><TextBlock Name="Report" Foreground="#AED2D6" TextWrapping="Wrap"/>
  </StackPanel></Grid>
</Window>
'@
$window = [Windows.Markup.XamlReader]::Load((New-Object System.Xml.XmlNodeReader $layout))
function Open-App($name) {
    $app = Get-StartApps | Where-Object Name -eq $name | Select-Object -First 1
    if ($app) { Start-Process explorer.exe "shell:AppsFolder\$($app.AppID)" }
    else { $window.FindName('Report').Text = "Приложение $name ещё не установлено. Откройте SETUP.CMD на диске NEXUS." }
}
$installedNames = @(Get-StartApps | Select-Object -ExpandProperty Name)
$missing = @('ChatGPT','Claude' | Where-Object { $_ -notin $installedNames })
if ($missing.Count) {
    $window.FindName('Report').Text = 'Требуется установка: ' + ($missing -join ', ')
    $window.FindName('Install').Visibility = 'Visible'
}
$window.FindName('Install').Add_Click({
    $media = @(Get-Volume -FileSystemLabel NEXUS -ErrorAction SilentlyContinue | Where-Object DriveLetter)
    if ($media.Count -ne 1) { $window.FindName('Report').Text = 'Подключите диск NexusSetup.iso и повторите.'; return }
    Start-Process ($media[0].DriveLetter + ':\Setup.cmd')
})
$window.FindName('Chat').Add_Click({ Open-App 'ChatGPT' })
$window.FindName('Claude').Add_Click({ Open-App 'Claude' })
$window.FindName('Files').Add_Click({ Start-Process explorer.exe ([Environment]::GetFolderPath('MyDocuments')) })
$window.FindName('Browser').Add_Click({
    Start-Process powershell.exe "-STA -WindowStyle Hidden -NoProfile -ExecutionPolicy Bypass -File `"$PSScriptRoot\Browser.ps1`""
})
$window.FindName('Messenger').Add_Click({
    Start-Process powershell.exe "-STA -WindowStyle Hidden -NoProfile -ExecutionPolicy Bypass -File `"$PSScriptRoot\Browser.ps1`" -Messenger"
})
$window.FindName('Network').Add_Click({ Start-Process powershell.exe "-NoProfile -ExecutionPolicy Bypass -File `"$PSScriptRoot\Check.ps1`"" })
$flag = Join-Path $PSScriptRoot 'node-check.enabled'
$toggle = $window.FindName('Observe')
$state = $window.FindName('NodeState')
$toggle.ToolTip = 'Через выбранный узел выполняются запросы к IPinfo, Tor Project, GitHub (список VPN X4BNet) и Spamhaus при входе и каждые 15 минут.'
$toggle.IsChecked = Test-Path $flag
$script:nextCheck = [datetime]::MinValue
$script:nodeJob = $null
function Stop-NodeCheck {
    if ($script:nodeJob) { Remove-Job $script:nodeJob -Force; $script:nodeJob = $null }
}
$toggle.Add_Checked({
    if ([Windows.MessageBox]::Show($toggle.ToolTip,'Nexus Desktop','OKCancel') -ne 'OK') { $toggle.IsChecked = $false; return }
    New-Item $flag -ItemType File -Force | Out-Null
    $script:nextCheck = [datetime]::MinValue
})
$toggle.Add_Unchecked({ Stop-NodeCheck; Remove-Item $flag -ErrorAction SilentlyContinue; $state.Text = '' })
$timer = New-Object Windows.Threading.DispatcherTimer
$timer.Interval = [timespan]::FromSeconds(2)
$timer.Add_Tick({
    if (!$toggle.IsChecked) { return }
    if ($script:nodeJob) {
        if ($script:nodeJob.State -in 'Completed','Failed','Stopped') {
            $report = Receive-Job $script:nodeJob -ErrorAction SilentlyContinue
            $state.Text = if ($report) { "$report" } else { 'Проверка недоступна.' }
            Stop-NodeCheck
            $script:nextCheck = [datetime]::UtcNow.AddMinutes(15)
        }
    } elseif ([datetime]::UtcNow -ge $script:nextCheck) {
        $state.Text = 'Проверяем выходной IP…'
        $script:nodeJob = Start-Job -ScriptBlock { param($entry) & $entry } -ArgumentList (Join-Path $PSScriptRoot Node.ps1)
    }
})
$timer.Start()
$window.Add_Closed({ $timer.Stop(); Stop-NodeCheck })
$null = $window.ShowDialog()
