import csv
import io
import unittest
from unittest.mock import patch

import add_windows_path


class AddWindowsPathTests(unittest.TestCase):
    def test_component_uses_executable_file_row(self):
        with patch.object(
            add_windows_path,
            "table",
            return_value=[
                ["File", "Component_", "FileName"],
                ["s72", "s72", "l255"],
                ["File", "File"],
                ["file_license", "c_license", "LICENSE"],
                ["file_exe", "c_resync.exe_12345678", "RESYNC~1.EXE|resync.exe"],
            ],
        ):
            self.assertEqual(
                add_windows_path.component_for_executable("release.msi"),
                "c_resync.exe_12345678",
            )

    def test_msi_authors_environment_and_both_actions(self):
        actions = [
            ["Action", "Condition", "Sequence"],
            ["s72", "L255", "i2"],
            ["InstallExecuteSequence", "Action"],
        ]
        environment = [
            ["Environment", "Name", "Value", "Component_"],
            ["s72", "L255", "L0", "s72"],
            ["Environment", "Environment"],
            ["ResyncPath", "=-*Path", "[~];[INSTALLFOLDER]", "c_resync.exe_12345678"],
        ]
        exported = []

        def export(_msi, name):
            if name == "InstallExecuteSequence":
                return actions
            return environment

        def command(argv, **_kwargs):
            if argv[2] == "-i":
                with open(argv[3], newline="", encoding="utf-8") as stream:
                    exported.extend(
                        csv.reader(io.StringIO(stream.read()), delimiter="\t")
                    )
            if argv[2] == "-q":
                action = (
                    "RemoveEnvironmentStrings"
                    if "RemoveEnvironmentStrings" in argv[3]
                    else "WriteEnvironmentStrings"
                )
                actions.append(
                    [action, "", "3300" if action.startswith("Remove") else "5200"]
                )

        with (
            patch.object(
                add_windows_path,
                "component_for_executable",
                return_value="c_resync.exe_12345678",
            ),
            patch.object(add_windows_path, "table", side_effect=export),
            patch.object(
                add_windows_path.subprocess,
                "check_output",
                return_value="File\nInstallExecuteSequence\n",
            ),
            patch.object(add_windows_path.subprocess, "run", side_effect=command),
        ):
            add_windows_path.add_path("release.msi")

        self.assertEqual(exported, environment)
        self.assertEqual(
            {row[0] for row in actions[3:]},
            {"RemoveEnvironmentStrings", "WriteEnvironmentStrings"},
        )


if __name__ == "__main__":
    unittest.main()
