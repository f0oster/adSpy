#Requires -Modules ActiveDirectory
<#
.SYNOPSIS
    Makes many harmless changes to existing user objects, to give adSpy something to record.

.DESCRIPTION
    For a LAB directory. In each round it picks users at random under -SearchBase and
    changes a few descriptive attributes on each (description, title, department, company,
    office, telephone number). With -Group it also adds and removes those users from that
    group, which produces membership changes on the group.

    It never touches passwords, account state, logon names or permissions. Protected
    accounts (adminCount = 1), krbtgt, Administrator and Guest are left alone.

    Before the first change it saves the original values to a CSV file. Run the script
    again with -RevertFrom and that file to put everything back.

    adSpy records the latest state of an object at each poll, so changes made to the same
    user within one poll interval show up as a single version. -DelaySeconds spaces the
    rounds out; set it to at least the poll interval to get one version per round.

.EXAMPLE
    .\Generate-TestChanges.ps1 -SearchBase 'OU=Staff,OU=Accounts,DC=example,DC=com' -WhatIf
    Shows what would be changed without changing anything.

.EXAMPLE
    .\Generate-TestChanges.ps1 -SearchBase 'OU=Staff,OU=Accounts,DC=example,DC=com' -Rounds 20 -UsersPerRound 50 -Group 'adSpy Test Group'

.EXAMPLE
    .\Generate-TestChanges.ps1 -RevertFrom .\adspy-test-backup-20261215-173000.csv
#>
[CmdletBinding(SupportsShouldProcess, DefaultParameterSetName = 'Generate')]
param(
    # The OU or container whose users are changed, including those in OUs beneath it.
    [Parameter(Mandatory, ParameterSetName = 'Generate')]
    [string]$SearchBase,

    [Parameter(ParameterSetName = 'Generate')]
    [ValidateRange(1, 10000)]
    [int]$Rounds = 10,

    [Parameter(ParameterSetName = 'Generate')]
    [ValidateRange(1, 100000)]
    [int]$UsersPerRound = 25,

    # The pause between rounds.
    [Parameter(ParameterSetName = 'Generate')]
    [ValidateRange(0, 3600)]
    [int]$DelaySeconds = 10,

    # A group to add users to and remove them from. Use one made for testing.
    [Parameter(ParameterSetName = 'Generate')]
    [string]$Group,

    # Where the original values are saved.
    [Parameter(ParameterSetName = 'Generate')]
    [string]$BackupPath = ".\adspy-test-backup-$(Get-Date -Format 'yyyyMMdd-HHmmss').csv",

    # A backup file written by an earlier run. Restores the values in it.
    [Parameter(Mandatory, ParameterSetName = 'Revert')]
    [string]$RevertFrom
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$Attributes = 'description', 'title', 'department', 'company', 'physicalDeliveryOfficeName', 'telephoneNumber'

$Values = @{
    description                = 'Contractor', 'Shared mailbox owner', 'On secondment', 'Returning from leave', 'Team lead', 'Night shift', 'Project Falcon', 'Awaiting review'
    title                      = 'Analyst', 'Senior Analyst', 'Engineer', 'Senior Engineer', 'Manager', 'Coordinator', 'Consultant', 'Administrator'
    department                 = 'Finance', 'Engineering', 'Operations', 'Sales', 'Support', 'Legal', 'People', 'Research'
    company                    = 'Example Pty Ltd', 'Example Holdings', 'Example Labs', 'Example Services'
    physicalDeliveryOfficeName = 'Sydney', 'Melbourne', 'Brisbane', 'Perth', 'Adelaide', 'Remote'
}

function New-Value([string]$Attribute) {
    if ($Attribute -eq 'telephoneNumber') {
        return '+61 2 {0:D4} {1:D4}' -f (Get-Random -Minimum 5000 -Maximum 9999), (Get-Random -Minimum 0 -Maximum 9999)
    }
    # A number on the end, so that a value picked twice in a row is still a change.
    return '{0} ({1})' -f ($Values[$Attribute] | Get-Random), (Get-Random -Minimum 100 -Maximum 999)
}

# ---------------------------------------------------------------- revert

if ($PSCmdlet.ParameterSetName -eq 'Revert') {
    $rows = @(Import-Csv -Path $RevertFrom)
    Write-Host "Restoring $($rows.Count) users from $RevertFrom"
    $restored = 0
    $failed = 0
    foreach ($row in $rows) {
        try {
            $replace = @{}
            $clear = @()
            foreach ($attribute in $Attributes) {
                if ([string]::IsNullOrEmpty($row.$attribute)) { $clear += $attribute } else { $replace[$attribute] = $row.$attribute }
            }
            $set = @{ Identity = $row.ObjectGUID }
            if ($replace.Count -gt 0) { $set.Replace = $replace }
            if ($clear.Count -gt 0) { $set.Clear = $clear }
            Set-ADUser @set

            if ($row.Group) {
                if ($row.InGroup -eq 'True') {
                    Add-ADGroupMember -Identity $row.Group -Members $row.ObjectGUID -Confirm:$false
                } else {
                    Remove-ADGroupMember -Identity $row.Group -Members $row.ObjectGUID -Confirm:$false
                }
            }
            $restored++
        } catch {
            $failed++
            Write-Warning "Could not restore $($row.DistinguishedName): $($_.Exception.Message)"
        }
    }
    Write-Host "Restored $restored users, $failed failed."
    return
}

# ---------------------------------------------------------------- generate

$filter = '(&(objectCategory=person)(objectClass=user)(!(adminCount=1))(!(sAMAccountName=krbtgt)))'
$users = @(Get-ADUser -LDAPFilter $filter -SearchBase $SearchBase -SearchScope Subtree -Properties $Attributes |
    Where-Object { $_.SID.Value -notmatch '-50[01]$' })

if ($users.Count -eq 0) {
    throw "No users to change under $SearchBase."
}

$groupDN = ''
$members = New-Object 'System.Collections.Generic.HashSet[string]'
if ($Group) {
    $adGroup = Get-ADGroup -Identity $Group -Properties adminCount, member
    if ($adGroup.adminCount -eq 1) {
        throw "$($adGroup.Name) is a protected group. Use a group made for testing."
    }
    $groupDN = $adGroup.DistinguishedName
    foreach ($dn in $adGroup.member) { [void]$members.Add($dn) }
}

Write-Host "$($users.Count) users under $SearchBase. $Rounds rounds of up to $UsersPerRound users, $DelaySeconds seconds apart."

$users | ForEach-Object {
    $row = [ordered]@{ ObjectGUID = $_.ObjectGUID; DistinguishedName = $_.DistinguishedName }
    foreach ($attribute in $Attributes) { $row[$attribute] = $_.$attribute }
    $row.Group = $groupDN
    $row.InGroup = $members.Contains($_.DistinguishedName)
    [pscustomobject]$row
} | Export-Csv -Path $BackupPath -NoTypeInformation -Encoding UTF8
if (-not $WhatIfPreference) {
    Write-Host "Original values saved to $BackupPath"
}

$changed = 0
$failed = 0
for ($round = 1; $round -le $Rounds; $round++) {
    $picked = @($users | Get-Random -Count ([Math]::Min($UsersPerRound, $users.Count)))
    foreach ($user in $picked) {
        try {
            $replace = @{}
            $clear = @()
            foreach ($attribute in ($Attributes | Get-Random -Count (Get-Random -Minimum 1 -Maximum 4))) {
                # Now and then an attribute is emptied instead of set.
                if ((Get-Random -Maximum 10) -eq 0) { $clear += $attribute } else { $replace[$attribute] = New-Value $attribute }
            }
            $set = @{ Identity = $user.ObjectGUID }
            if ($replace.Count -gt 0) { $set.Replace = $replace }
            if ($clear.Count -gt 0) { $set.Clear = $clear }
            Set-ADUser @set

            # About one user in four also joins or leaves the group.
            if ($groupDN -and (Get-Random -Maximum 4) -eq 0) {
                if ($members.Contains($user.DistinguishedName)) {
                    Remove-ADGroupMember -Identity $groupDN -Members $user.ObjectGUID -Confirm:$false
                    if (-not $WhatIfPreference) { [void]$members.Remove($user.DistinguishedName) }
                } else {
                    Add-ADGroupMember -Identity $groupDN -Members $user.ObjectGUID
                    if (-not $WhatIfPreference) { [void]$members.Add($user.DistinguishedName) }
                }
            }
            $changed++
        } catch {
            $failed++
            Write-Warning "Could not change $($user.DistinguishedName): $($_.Exception.Message)"
        }
    }
    Write-Host ("Round {0} of {1}: {2} users" -f $round, $Rounds, $picked.Count)
    if ($round -lt $Rounds -and $DelaySeconds -gt 0 -and -not $WhatIfPreference) {
        Start-Sleep -Seconds $DelaySeconds
    }
}

Write-Host "Done. $changed changes made, $failed failed."
if (-not $WhatIfPreference) {
    Write-Host "To undo: .\$($MyInvocation.MyCommand.Name) -RevertFrom '$BackupPath'"
}
