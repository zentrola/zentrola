#requires -Version 5.1
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$outputFull = Join-Path $projectRoot 'third_party_licenses'

# Go modules whose own license does not cover code embedded in them (go-pdfium embeds pdfium.wasm).
$embeddedCodeModules = @('github.com/klippa-app/go-pdfium')

$staging = Join-Path $projectRoot '.cache\third-party-licenses-staging'
if (Test-Path -LiteralPath $staging) {
    Remove-Item -LiteralPath $staging -Recurse -Force
}
New-Item -ItemType Directory -Path $staging | Out-Null

function ConvertTo-SafeName {
    param([Parameter(Mandatory = $true)][string]$Value)
    return $Value -replace '[^A-Za-z0-9._@+-]', '_'
}

# Upstream license files are sometimes stored with CRLF (TypeScript's LICENSE.txt, the override
# directory checked out on Windows), while .gitattributes keeps third_party_licenses as LF. Copying
# them verbatim would rewrite every such file on Windows and show up as a diff of the whole file, so
# the line endings are normalized here. ISO-8859-1 maps every byte to one character, which keeps the
# original encoding intact while the newlines are replaced.
function Copy-LicenseFile {
    param(
        [Parameter(Mandatory = $true)][string]$Source,
        [Parameter(Mandatory = $true)][string]$Destination
    )
    $latin1 = [Text.Encoding]::GetEncoding(28591)
    $content = $latin1.GetString([IO.File]::ReadAllBytes($Source)) -replace "`r`n", "`n"
    $parent = Split-Path -Parent $Destination
    if ($parent -and !(Test-Path -LiteralPath $parent)) {
        New-Item -ItemType Directory -Path $parent -Force | Out-Null
    }
    [IO.File]::WriteAllBytes($Destination, $latin1.GetBytes($content))
}

function Copy-LicenseFiles {
    param(
        [Parameter(Mandatory = $true)][string]$Source,
        [Parameter(Mandatory = $true)][string]$Destination
    )
    $licenses = @(Get-ChildItem -LiteralPath $Source -File | Where-Object {
        $_.Name -match '^(LICENSE|LICENCE|COPYING|NOTICE)(\.(txt|md|libyaml))?$'
    })
    if (!$licenses) {
        return $false
    }
    New-Item -ItemType Directory -Path $Destination -Force | Out-Null
    foreach ($license in $licenses) {
        Copy-LicenseFile -Source $license.FullName -Destination (Join-Path $Destination $license.Name)
    }
    return $true
}

Push-Location $projectRoot
try {
    $goModules = & go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/server ./cmd/web |
        Where-Object { $_ } |
        Sort-Object -Unique
    if ($LASTEXITCODE -ne 0) {
        throw 'Unable to enumerate Go runtime dependencies.'
    }
    foreach ($entry in $goModules) {
        $parts = $entry -split '\|', 3
        $destination = Join-Path $staging ('go\{0}@{1}' -f (ConvertTo-SafeName $parts[0]), (ConvertTo-SafeName $parts[1]))
        if (!(Copy-LicenseFiles -Source $parts[2] -Destination $destination)) {
            throw ('No license file found for Go module {0}@{1}.' -f $parts[0], $parts[1])
        }
        # Licenses of compiled third-party code embedded in a module come from an override directory.
        $moduleDirectory = 'go\{0}@{1}' -f (ConvertTo-SafeName $parts[0]), (ConvertTo-SafeName $parts[1])
        $embedded = Join-Path $projectRoot (Join-Path 'scripts\third_party_license_overrides' $moduleDirectory)
        if (Test-Path -LiteralPath $embedded) {
            foreach ($file in @(Get-ChildItem -LiteralPath $embedded -File -Recurse)) {
                $relative = $file.FullName.Substring($embedded.Length).TrimStart('\')
                Copy-LicenseFile -Source $file.FullName -Destination (Join-Path $destination $relative)
            }
        } elseif ($embeddedCodeModules -contains $parts[0]) {
            throw ('Go module {0}@{1} embeds compiled third-party code; add its licenses under scripts\third_party_license_overrides\{2}.' -f $parts[0], $parts[1], $moduleDirectory)
        }
    }

    $nodeScript = @'
const fs = require('fs')
const path = require('path')
const lock = require('./web/package-lock.json')
for (const [packagePath, metadata] of Object.entries(lock.packages)) {
  if (!packagePath || metadata.dev === true) continue
  const name = packagePath.replace(/^node_modules\//, '')
  console.log([name, metadata.version, metadata.license || '', path.join('web', packagePath)].join('|'))
}
'@
    $npmPackages = & node -e $nodeScript
    if ($LASTEXITCODE -ne 0) {
        throw 'Unable to enumerate npm runtime dependencies.'
    }
    foreach ($entry in $npmPackages) {
        $parts = $entry -split '\|', 4
        $packageDirectory = 'npm\{0}@{1}' -f (ConvertTo-SafeName $parts[0]), (ConvertTo-SafeName $parts[1])
        $destination = Join-Path $staging $packageDirectory
        if (!(Copy-LicenseFiles -Source (Join-Path $projectRoot $parts[3]) -Destination $destination)) {
            $override = Join-Path $projectRoot (Join-Path 'scripts\third_party_license_overrides' $packageDirectory)
            if (!(Test-Path -LiteralPath $override) -or !(Copy-LicenseFiles -Source $override -Destination $destination)) {
                throw ('No license text found for npm package {0}@{1} (declared license: {2}).' -f $parts[0], $parts[1], $parts[2])
            }
        }
    }
} finally {
    Pop-Location
}

if (Test-Path -LiteralPath $outputFull) {
    Remove-Item -LiteralPath $outputFull -Recurse -Force
}
Move-Item -LiteralPath $staging -Destination $outputFull
Write-Host ('Third-party license files synchronized at {0}' -f $outputFull)
