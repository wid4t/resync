"""Add an MSI-owned machine PATH entry for nFPM's INSTALLFOLDER.

nFPM v2.49.2 does not expose the Windows Installer Environment table. Author
that table after packaging so install, repair, rollback, and uninstall remain
Windows Installer transactions instead of modifying PATH in a script.
"""

import csv
import io
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path


def table(msi: str, name: str) -> list[list[str]]:
    output = subprocess.check_output(["msiinfo", "export", msi, name], text=True)
    return list(csv.reader(io.StringIO(output), delimiter="\t"))


def component_for_executable(msi: str) -> str:
    rows = table(msi, "File")
    columns = rows[0]
    component_index = columns.index("Component_")
    name_index = columns.index("FileName")
    matches = [
        row[component_index]
        for row in rows[3:]
        if row and row[name_index].split("|")[-1].casefold() == "resync.exe"
    ]
    if len(matches) != 1 or not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_.]*", matches[0]):
        raise ValueError("MSI must have exactly one resync.exe component")
    return matches[0]


def add_path(msi: str) -> None:
    if (
        "Environment"
        in subprocess.check_output(["msiinfo", "tables", msi], text=True).splitlines()
    ):
        raise ValueError("MSI already has an Environment table")
    component = component_for_executable(msi)
    rows = table(msi, "InstallExecuteSequence")
    actions = {row[0] for row in rows[3:] if row}
    with tempfile.TemporaryDirectory() as temp:
        idt = Path(temp, "Environment.idt")
        with idt.open("w", newline="", encoding="utf-8") as stream:
            writer = csv.writer(stream, delimiter="\t", lineterminator="\r\n")
            writer.writerow(["Environment", "Name", "Value", "Component_"])
            writer.writerow(["s72", "L255", "L0", "s72"])
            writer.writerow(["Environment", "Environment"])
            writer.writerow(["ResyncPath", "=-*Path", "[~];[INSTALLFOLDER]", component])
        subprocess.run(["msibuild", msi, "-i", str(idt)], check=True)
    for action, sequence in (
        ("RemoveEnvironmentStrings", 3300),
        ("WriteEnvironmentStrings", 5200),
    ):
        if action not in actions:
            subprocess.run(
                [
                    "msibuild",
                    msi,
                    "-q",
                    f"INSERT INTO `InstallExecuteSequence` (`Action`, `Condition`, `Sequence`) VALUES ('{action}', '', {sequence})",
                ],
                check=True,
            )
    env = table(msi, "Environment")
    if env[3:] != [["ResyncPath", "=-*Path", "[~];[INSTALLFOLDER]", component]]:
        raise ValueError("MSI PATH environment row was not written")
    actions = {row[0] for row in table(msi, "InstallExecuteSequence")[3:] if row}
    if not {"RemoveEnvironmentStrings", "WriteEnvironmentStrings"} <= actions:
        raise ValueError("MSI is missing environment actions")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not os.path.isfile(sys.argv[1]):
        raise SystemExit("usage: python3 packaging/add_windows_path.py installer.msi")
    add_path(sys.argv[1])
