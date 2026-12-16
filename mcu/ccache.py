import shutil

Import("env")

ccache = shutil.which("ccache")
if ccache:
    for com_var, tool_token in (("CCCOM", "$CC"), ("CXXCOM", "$CXX")):
        val = str(env.get(com_var, ""))
        if tool_token in val and ccache not in val:
            env[com_var] = val.replace(tool_token, f"{ccache} {tool_token}", 1)
