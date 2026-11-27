"""Pure deterministic Strata rules, not Strata's process-owning WorkerSession.

Source: Niko1221/Strata v0.2.16, commit
64524fb9fc82222ddce554c0643b64f056ec8366, MIT (adjacent LICENSE).
Only tune_knobs.py and user_args.py are vendored; tune_knobs has one
package-local import adaptation. ModelDock owns all measurement/lifecycle.
"""
