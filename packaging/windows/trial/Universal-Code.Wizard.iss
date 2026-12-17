; Universal-Code, local Windows x64 wizard. No enrollment or background updater.
#ifndef Payload
  #error "Use New-TrialWizard.ps1"
#endif
#ifdef SmokeRoot
  #define Identity "UniversalCode.Wizard.Test." + SmokeID
  #define LiveLock "UniversalCode.Wizard.Test.Lock." + SmokeID
  #define StartDir SmokeRoot + "\StartMenu"
  #define DeskDir SmokeRoot + "\Desktop"
#else
  #define Identity "UniversalCode.LocalTrial"
  #define LiveLock "wails-app-e3305a58-3d1e-4e2f-b4ca-d1032a737b96sim"
  #define StartDir "{userprograms}"
  #define DeskDir "{userdesktop}"
#endif
#define ShellName "Universal-Code"

[Setup]
AppId={#Identity}
#ifdef SmokeRoot
DefaultDirName={#SmokeRoot}\Programs\Universal-Code
AppName=Universal-Code 向导验证
#else
DefaultDirName={localappdata}\Programs\Universal-Code
AppName=Universal-Code 试用版
#endif
SetupMutex={#Identity}.Setup
AppVersion={#TrialVersion}
AppVerName=Universal-Code 试用版
AppPublisher=Universal-Code
VersionInfoVersion={#NumericVersion}
VersionInfoProductTextVersion={#TrialVersion}
VersionInfoDescription=Universal-Code 试用版安装向导
PrivilegesRequired=lowest
MinVersion=10.0
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
SetupIconFile={#Artwork}
UninstallDisplayName=Universal-Code 试用版
UninstallDisplayIcon={app}\Universal-Code.exe
WizardStyle=modern dynamic windows11
WizardSmallImageFile={#HeaderIcon}
WizardSmallImageFileDynamicDark={#HeaderIcon}
WizardSizePercent=108,104
DisableDirPage=no
UsePreviousAppDir=yes
DisableProgramGroupPage=yes
DisableWelcomePage=yes
DisableReadyPage=no
UsePreviousTasks=yes
DisableStartupPrompt=yes
ShowLanguageDialog=no
DirExistsWarning=no
CloseApplications=no
RestartApplications=no
Compression=lzma2/normal
SolidCompression=yes
OutputBaseFilename=Universal-Code-Setup-Wizard
ShowTasksTreeLines=no
ShowComponentSizes=no

[Languages]
Name: "zhCN"; MessagesFile: "{#LanguageFile}"

[LangOptions]
DialogFontName=Microsoft YaHei UI
DialogFontSize=10

[Messages]
SetupWindowTitle=%1
ButtonBack=上一步(&B)
ButtonNext=下一步(&N)
ButtonWizardBrowse=浏览(&R)…
WizardSelectDir=安装位置
SelectDirDesc=第 1 步，共 3 步
SelectDirLabel3=
SelectDirBrowseLabel=
DiskSpaceMBLabel=程序需要 [mb] MB，迁移数据另需目标磁盘空间
WizardSelectTasks=快捷方式
SelectTasksDesc=第 2 步，共 3 步
SelectTasksLabel2=在以下位置创建快捷方式
WizardReady=确认安装
ReadyLabel1=
ReadyLabel2a=
ReadyLabel2b=
WizardInstalling=正在安装
InstallingLabel=Universal-Code 试用版
StatusExtractFiles=正在复制文件…
FinishedHeadingLabel=安装完成
FinishedLabel=Universal-Code 试用版已就绪。
FinishedLabelNoIcons=Universal-Code 试用版已就绪。
ConfirmUninstall=卸载 %1？本地对话、项目和设置将保留。
UninstalledAll=%1 已卸载。
ExitSetupTitle=退出安装
ExitSetupMessage=退出向导并放弃本次更改？

[Tasks]
Name: "desktopicon"; Description: "桌面"
Name: "startmenu"; Description: "开始菜单"; Flags: unchecked

[Files]
Source: "{#Helper}"; Flags: dontcopy solidbreak
Source: "{#Payload}\Universal-Code.exe"; DestDir: "{app}"; Flags: ignoreversion solidbreak
Source: "{#Payload}\release-metadata.json"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Payload}\windows-compatibility.json"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Payload}\LOCAL-TEST-GUIDE.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{#DeskDir}\{#ShellName}"; Filename: "{app}\Universal-Code.exe"; WorkingDir: "{app}"; Tasks: desktopicon
Name: "{#StartDir}\{#ShellName}"; Filename: "{app}\Universal-Code.exe"; WorkingDir: "{app}"; Tasks: startmenu

[Run]
#ifndef SmokeRoot
Filename: "{app}\Universal-Code.exe"; WorkingDir: "{app}"; Description: "启动 Universal-Code"; Flags: nowait postinstall skipifsilent
#endif

[Code]
const
  UninstallKey = 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{#Identity}_is1';
  LiveMutex = '{#LiveLock}';
var
  WorkEdit, DataEdit: TNewPathEdit;
  WorkBrowse, DataBrowse: TNewButton;
  WorkHint, DataHint, AppTitle: TNewStaticText;
  OriginalData, PreferencesIssue: String;
  DataManaged: Boolean;
  PreviousDir, PreviousUninstaller, OriginalWork, HelperExe, OptionsFile, ChosenLinks: String;
  Review: array[0..8] of TNewStaticText;
  CanReadWork, Moved: Boolean;

function NormalPath(const Value: String): String;
begin
  Result := RemoveBackslashUnlessRoot(Trim(Value));
end;

function SamePath(const Left, Right: String): Boolean;
begin
  Result := CompareText(NormalPath(Left),NormalPath(Right)) = 0;
end;

function WorkChanged: Boolean;
begin
  Result := CanReadWork and (not SamePath(OriginalWork, WorkEdit.Text));
end;

function DataChanged: Boolean;
begin
  Result := CanReadWork and not SamePath(OriginalData, DataEdit.Text);
end;

function RunHelper(const Op, DataFile: String): Integer;
var Code: Integer;
begin
  if Exec(HelperExe, Op + ' "' + DataFile + '"', ExpandConstant('{tmp}'),
       SW_HIDE, ewWaitUntilTerminated, Code) then Result := Code else Result := -1;
end;

function FolderStatus(const Op: String): String;
var V: TArrayOfString; Code: Integer;
begin
  Result := '';
  if not CanReadWork then begin
    Result := '无法读取当前目录设置。请检查数据盘连接，退出应用后重新打开向导。';
    exit;
  end;
  if (Op='check') and not SamePath(PreviousDir,WizardDirValue) and
      (FileExists(AddBackslash(WizardDirValue)+'Universal-Code.exe') or
       FileExists(AddBackslash(WizardDirValue)+'release-metadata.json') or
       FileExists(AddBackslash(WizardDirValue)+'LOCAL-TEST-GUIDE.txt') or
       FileExists(AddBackslash(WizardDirValue)+'windows-compatibility.json')) then begin
    Result := '安装目录已有同名文件，请选择其他文件夹。';
    exit;
  end;
  SetArrayLength(V,6);
  V[0] := NormalPath(WizardDirValue);
  V[1] := NormalPath(WorkEdit.Text);
  V[2] := OriginalWork;
  V[3] := PreviousDir;
  V[4] := NormalPath(DataEdit.Text);
  V[5] := OriginalData;
  if not SaveStringsToUTF8File(OptionsFile,V,False) then begin
    Result := '无法保存临时选项。请检查磁盘剩余空间。';
    exit;
  end;
  Code := RunHelper(Op, OptionsFile);
  case Code of
    0: Result := '';
    10: Result := '无法读取应用配置。请关闭应用后重试。';
    12: Result := '请选择有效的本机安装文件夹。';
    13: Result := '请选择有效的本机工作文件夹。';
    14: Result := '安装目录与工作目录不能相同，也不能互相包含。';
    15: Result := '请为程序、应用数据和工作区分别选择独立的文件夹。';
    16: Result := '目录设置已更改，请重新打开向导。';
    17: Result := '无法创建工作目录。请检查文件夹的写入权限。';
    18: Result := '无法保存工作目录，请在应用设置中检查。';
    19: Result := '请选择原安装目录，或选择与它互不包含的新目录。';
    20: Result := '请选择本机的应用数据目录，避开磁盘根目录和链接。';
    23: Result := '应用数据目录已有文件，请选择空文件夹或新建文件夹。';
    24: Result := '本地数据库正在使用，请关闭正在访问它的程序。';
    25: Result := '未能复制或校验应用数据，请检查目标磁盘空间和文件夹权限。';
    26: Result := '应用数据目录由环境变量 UNIVERSAL_CODE_HOME 指定。';
    27: Result := '已有待执行的迁移，请先在应用的“设置 → 常规”中取消。';
  else
    Result := '未能验证所选目录。请重启安装向导。';
  end;
end;

procedure ChooseFolder(Sender: TObject);
var Edit: TNewPathEdit; Prompt, Dir: String;
begin
  if Sender=WizardForm.DirBrowseButton then begin
    Edit := WizardForm.DirEdit;
    Prompt := '选择程序安装目录';
  end else if Sender=DataBrowse then begin
    Edit := DataEdit;
    Prompt := '选择空文件夹存放应用数据';
  end else begin
    Edit := WorkEdit;
    Prompt := '选择新工作区的默认文件夹';
  end;
  Dir := NormalPath(Edit.Text);
  if BrowseForFolder(Prompt,Dir,True) then Edit.Text := Dir;
end;

function FieldLabel(const Text: String; Y: Integer; Bold: Boolean): TNewStaticText;
begin
  Result := TNewStaticText.Create(WizardForm);
  Result.Parent := WizardForm.SelectDirPage;
  Result.AutoSize := True;
  Result.Left := WizardForm.DirEdit.Left;
  Result.Top := Y;
  if Bold then Result.Font.Style := [fsBold];
  Result.Caption := Text;
end;

procedure DirectoryRow(var Edit: TNewPathEdit; var Browse: TNewButton; const Text, ButtonText, Value: String; Y: Integer; Enabled: Boolean);
var Title: TNewStaticText;
begin
  Title := FieldLabel(Text,Y,True);
  Edit := TNewPathEdit.Create(WizardForm);
  Edit.Parent := WizardForm.SelectDirPage;
  Edit.Left := WizardForm.DirEdit.Left;
  Edit.Top := Title.Top + Title.Height + ScaleY(5);
  Edit.Width := WizardForm.DirEdit.Width;
  Edit.Anchors := [akLeft,akTop,akRight];
  Edit.Text := Value;
  Edit.ReadOnly := not Enabled;
  Title.FocusControl := Edit;
  Browse := TNewButton.Create(WizardForm);
  Browse.Parent := WizardForm.SelectDirPage;
  Browse.Left := WizardForm.DirBrowseButton.Left;
  Browse.Width := WizardForm.DirBrowseButton.Width;
  Browse.Height := WizardForm.DirBrowseButton.Height;
  Browse.Top := Edit.Top + (Edit.Height - Browse.Height) div 2;
  Browse.Caption := ButtonText;
  Browse.OnClick := @ChooseFolder;
  Browse.Anchors := [akTop,akRight];
  Browse.Enabled := Enabled;
end;

procedure InitializeWizard;
var Rows: TArrayOfString; InitFile: String; Gap, Y: Integer;
begin
  RegQueryStringValue(HKCU,UninstallKey,'InstallLocation',PreviousDir);
  PreviousDir := NormalPath(PreviousDir);
  RegQueryStringValue(HKCU,UninstallKey,'UninstallString',PreviousUninstaller);
  PreviousUninstaller := RemoveQuotes(PreviousUninstaller);
  ExtractTemporaryFile('TrialPreferences.exe');
  HelperExe := ExpandConstant('{tmp}\TrialPreferences.exe');
  InitFile := ExpandConstant('{tmp}\current.txt');
  OptionsFile := ExpandConstant('{tmp}\choices.txt');
  CanReadWork := False;
  if RunHelper('inspect',InitFile)=0 then
    if LoadStringsFromFile(InitFile, Rows) and (GetArrayLength(Rows)>=3) then begin
      OriginalWork := Rows[0];
      OriginalData := Rows[1];
      DataManaged := Rows[2]='managed';
      CanReadWork := (OriginalWork<>'') and (OriginalData<>'');
    end;
  WizardForm.SelectDirBitmapImage.Visible := False;
  WizardForm.SelectDirLabel.Visible := False;
  WizardForm.SelectDirBrowseLabel.Visible := False;
  WizardForm.DirEdit.BringToFront;
  WizardForm.DirBrowseButton.BringToFront;
  WizardForm.DirBrowseButton.OnClick := @ChooseFolder;
  WizardForm.TasksList.MinItemHeight := ScaleY(34);
  WizardForm.ReadyMemo.WordWrap := True;
  WizardForm.ReadyMemo.ScrollBars := ssVertical;
  WizardForm.ReadyMemo.BorderStyle := bsNone;
  WizardForm.ReadyMemo.Color := WizardForm.Color;
  for Y:=0 to 8 do begin
    Review[Y] := TNewStaticText.Create(WizardForm);
    Review[Y].Parent := WizardForm.ReadyPage;
    Review[Y].AutoSize := False;
    Review[Y].WordWrap := True;
    Review[Y].ShowAccelChar := False;
    Review[Y].Anchors := [akLeft,akTop,akRight];
    if (Y<8) and ((Y mod 2)=0) then Review[Y].Font.Style := [fsBold];
  end;
  WizardForm.BackButton.Left := WizardForm.NextButton.Left - WizardForm.BackButton.Width - ScaleX(10);
  Gap := ScaleY(5);
  AppTitle := FieldLabel('程序安装目录', ScaleY(2), True);
  WizardForm.DirEdit.Top := AppTitle.Top + AppTitle.Height + Gap;
  WizardForm.DirBrowseButton.Top := WizardForm.DirEdit.Top + (WizardForm.DirEdit.Height-WizardForm.DirBrowseButton.Height) div 2;
  AppTitle.FocusControl := WizardForm.DirEdit;
  Y := WizardForm.DirEdit.Top + WizardForm.DirEdit.Height + ScaleY(14);
  DirectoryRow(DataEdit,DataBrowse,'应用数据目录','浏览(&D)…',OriginalData,Y,CanReadWork and not DataManaged);
  DataHint := FieldLabel('存放会话记录和设置。更换目录时，原数据保留为备份。',DataEdit.Top+DataEdit.Height+ScaleY(4),False);
  if DataManaged then DataHint.Caption := '由环境变量 UNIVERSAL_CODE_HOME 指定。';
  Y := DataHint.Top + DataHint.Height + ScaleY(13);
  DirectoryRow(WorkEdit,WorkBrowse,'默认工作目录','浏览(&W)…',OriginalWork,Y,CanReadWork);
  WorkHint := FieldLabel('未指定项目时，新对话在这里创建文件夹。已有文件保持原位。',WorkEdit.Top+WorkEdit.Height+ScaleY(4),False);
  if not CanReadWork then WorkHint.Caption := '未能读取当前设置。请关闭应用后重新打开向导。';
#ifdef SmokeRoot
  if CanReadWork and not DataManaged and (ExpandConstant('{param:DATADIR}')<>'') then DataEdit.Text := ExpandConstant('{param:DATADIR}');
  if CanReadWork and (ExpandConstant('{param:CHATDIR}')<>'') then WorkEdit.Text := ExpandConstant('{param:CHATDIR}');
#endif
end;

function NextButtonClick(CurPageID: Integer): Boolean;
var Problem: String;
begin
  Result := True;
  if CurPageID=wpSelectDir then begin
    DataEdit.Text := NormalPath(DataEdit.Text);
    WorkEdit.Text := NormalPath(WorkEdit.Text);
    Problem := FolderStatus('check');
    if Problem<>'' then begin
      SuppressibleMsgBox(Problem,mbError,MB_OK,IDOK);
      Result := False;
    end;
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  if StrToInt64Def(GetPreviousData('SourceEpoch','0'),0) > {#SourceEpoch} then begin
    Result := '已安装更新的试用版。请使用较新的安装包。';
    exit;
  end;
  if CheckForMutexes(LiveMutex) then begin
    Result := '请保存工作并退出 Universal-Code，再点击“重试”。';
    exit;
  end;
  Moved := (PreviousDir<>'') and not SamePath(PreviousDir, WizardDirValue);
  Result := FolderStatus('check');
end;

function InitializeUninstall(): Boolean;
begin
  Result := not CheckForMutexes(LiveMutex);
  if not Result then SuppressibleMsgBox('请先退出 Universal-Code，再卸载。',mbError,MB_OK,IDOK);
end;

function UpdateReadyMemo(Space, NewLine, UserInfo, Dir, InstallType, Components, Group, Tasks: String): String;
var Choices: String;
begin
  Choices := '';
  if WizardIsTaskSelected('desktopicon') then Choices:='桌面';
  if WizardIsTaskSelected('startmenu') then begin
    if Choices<>'' then Choices := Choices+'、';
    Choices := Choices+'开始菜单';
  end;
  if Choices='' then Choices:='不创建';
  ChosenLinks := Choices;
  Moved := (PreviousDir<>'') and not SamePath(PreviousDir, WizardDirValue);
  Result := '程序安装目录' + NewLine + Space + WizardDirValue + NewLine + NewLine +
    '应用数据目录' + NewLine + Space + NormalPath(DataEdit.Text) + NewLine + NewLine +
    '默认工作目录' + NewLine + Space + NormalPath(WorkEdit.Text) + NewLine + NewLine +
    '快捷方式' + NewLine + Space + Choices;
  if DataChanged then Result := Result + NewLine + NewLine + '应用数据将在校验后切换，原目录保留为备份。';
  if Moved then Result := Result + NewLine + NewLine + '旧程序将备份到原安装目录下的“安装前备份”文件夹。';
  if CheckForMutexes(LiveMutex) then Result := Result + NewLine + NewLine + '更新前，请保存工作并退出 Universal-Code。';
end;

procedure CancelButtonClick(CurPageID: Integer; var Cancel,Confirm: Boolean);
begin
  if (CurPageID=wpSelectDir) or (CurPageID=wpSelectTasks) or (CurPageID=wpReady) then
    Confirm := False;
end;

procedure ShowReview;
var I,Y: Integer; Fits: Boolean;
begin
  Review[0].Caption := '程序安装目录';
  Review[1].Caption := WizardDirValue;
  Review[2].Caption := '应用数据目录';
  Review[3].Caption := NormalPath(DataEdit.Text);
  Review[4].Caption := '默认工作目录';
  Review[5].Caption := NormalPath(WorkEdit.Text);
  Review[6].Caption := '快捷方式';
  Review[7].Caption := ChosenLinks;
  Review[8].Caption := '';
  if DataChanged then Review[8].Caption := '应用数据将在校验后切换，原目录保留为备份。';
  if Moved then begin
    if Review[8].Caption<>'' then Review[8].Caption:=Review[8].Caption+#13#10;
    Review[8].Caption := Review[8].Caption+'旧程序将备份到原安装目录下的“安装前备份”文件夹。';
  end;
  if CheckForMutexes(LiveMutex) then begin
    if Review[8].Caption<>'' then Review[8].Caption:=Review[8].Caption+#13#10;
    Review[8].Caption := Review[8].Caption+'更新前，请保存工作并退出 Universal-Code。';
  end;
  Y := ScaleY(3);
  for I:=0 to 8 do begin
    Review[I].Left := WizardForm.ReadyMemo.Left;
    Review[I].Width := WizardForm.ReadyMemo.Width;
    Review[I].Top := Y;
    WizardForm.AdjustLabelHeight(Review[I]);
    if Review[I].Caption<>'' then begin
      Y := Y + Review[I].Height;
      if (I mod 2)=0 then Y:=Y+ScaleY(3) else Y:=Y+ScaleY(10);
    end;
  end;
  Fits := Y <= WizardForm.ReadyPage.ClientHeight;
  for I:=0 to 8 do Review[I].Visible := Fits and (Review[I].Caption<>'');
  WizardForm.ReadyMemo.Visible := not Fits;
  WizardForm.ReadyLabel.Visible := not Fits;
end;

procedure CurPageChanged(CurPageID: Integer);
var Margin,Side: Integer;
begin
  Margin := WizardForm.InnerNotebook.Left;
  Side := ScaleY(34);
  WizardForm.WizardSmallBitmapImage.Stretch := True;
  WizardForm.WizardSmallBitmapImage.Width := Side;
  WizardForm.WizardSmallBitmapImage.Height := Side;
  WizardForm.WizardSmallBitmapImage.Left := WizardForm.MainPanel.ClientWidth - Side - Margin;
  WizardForm.WizardSmallBitmapImage.Top := ScaleY(8);
  WizardForm.PageNameLabel.Left := Margin;
  WizardForm.PageDescriptionLabel.Left := Margin;
  WizardForm.PageNameLabel.Font.Size := 13;
  WizardForm.PageNameLabel.Height := ScaleY(24);
  WizardForm.PageNameLabel.Top := ScaleY(5);
  WizardForm.PageDescriptionLabel.Top := WizardForm.PageNameLabel.Top + WizardForm.PageNameLabel.Height;
  if (CurPageID=wpFinished) and (PreferencesIssue<>'') then begin
    WizardForm.FinishedHeadingLabel.Caption := '程序已安装，目录设置未完成';
    WizardForm.FinishedLabel.Caption := PreferencesIssue;
    WizardForm.AdjustLabelHeight(WizardForm.FinishedLabel);
  end;
  if CurPageID=wpReady then begin
    WizardForm.PageDescriptionLabel.Visible := True;
    WizardForm.PageDescriptionLabel.Caption := '第 3 步，共 3 步';
    WizardForm.ReadyLabel.Caption := 'Universal-Code   ·   {#BuildLabel}';
    ShowReview;
    if PreviousDir<>'' then begin
      WizardForm.PageNameLabel.Caption := '确认更新';
      WizardForm.NextButton.Caption := '更新(&U)';
    end;
  end;
end;

procedure RegisterPreviousData(PreviousDataKey: Integer);
begin
  SetPreviousData(PreviousDataKey,'SourceEpoch','{#SourceEpoch}');
end;

procedure RemovePreviousShortcut(const Path: String);
var Shell, Link: Variant; Target, OldTarget: String;
begin
  if (PreviousDir='') or not FileExists(Path) then exit;
  OldTarget:=AddBackslash(PreviousDir)+'Universal-Code.exe';
  try
    Shell:=CreateOleObject('WScript.Shell');
    Link:=Shell.CreateShortcut(Path);
    Target:=Link.TargetPath;
    if SamePath(Target,OldTarget) and (String(Link.Arguments)='') then
      if not DeleteFile(Path) then
        SuppressibleMsgBox('快捷方式仍在使用，请稍后手动移除。',mbInformation,MB_OK,IDOK);
  except
    Log('Could not verify shortcut ownership. Kept existing shortcut.');
  end;
end;

procedure ArchivePrevious;
var Rows: TArrayOfString; Status: Integer;
begin
  if not Moved then exit;
  if not FileExists(AddBackslash(PreviousDir)+'Universal-Code.exe') then exit;
  SetArrayLength(Rows,3);
  Rows[0] := PreviousDir;
  Rows[1] := NormalPath(WizardDirValue);
  Rows[2] := PreviousUninstaller;
  Status := -1;
  if SaveStringsToUTF8File(OptionsFile,Rows,False) then Status := RunHelper('archive',OptionsFile);
  Log('Previous installation archive status: '+IntToStr(Status));
  if Status<>0 then
    SuppressibleMsgBox('新版已安装。旧程序未能完整归档，请保留原安装目录。',mbInformation,MB_OK,IDOK);
end;

procedure CurStepChanged(Step: TSetupStep);
var Problem: String;
begin
  if Step<>ssPostInstall then exit;
  if WorkChanged or DataChanged then begin
    WizardForm.StatusLabel.Caption := '正在保存目录设置…';
    if DataChanged then WizardForm.StatusLabel.Caption := '正在复制并校验应用数据…';
    Problem:=FolderStatus('apply');
    if Problem<>'' then begin
      PreferencesIssue := Problem + ' 可在“设置 → 常规 → 存储位置”重试。';
      Log('Storage change failed: '+Problem);
      SuppressibleMsgBox('程序已安装，目录设置未完成。'+#13#10+PreferencesIssue,mbError,MB_OK,IDOK);
    end;
  end;
  ArchivePrevious;
  if not WizardIsTaskSelected('desktopicon') then RemovePreviousShortcut(ExpandConstant('{#DeskDir}\{#ShellName}.lnk'));
  if not WizardIsTaskSelected('startmenu') then RemovePreviousShortcut(ExpandConstant('{#StartDir}\{#ShellName}.lnk'));
end;

function GetCustomSetupExitCode: Integer;
begin
  if PreferencesIssue<>'' then Result:=41 else Result:=0;
end;
