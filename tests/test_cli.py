from app.cli import main


def test_cli_import_reports_counts(
    db_path, fixture_paths, capsys
):
    exit_code = main(
        ["--db", str(db_path), "nvd", str(fixture_paths["nvd"])]
    )
    assert exit_code == 0
    output = capsys.readouterr().out
    assert "source=nvd" in output
    assert "created=3" in output

    main(["--db", str(db_path), "nvd", str(fixture_paths["nvd"])])
    output = capsys.readouterr().out
    assert "skipped=3" in output
